//go:build unix

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStopChildAllowsCancellationCleanup(t *testing.T) {
	const marker = "STC_TEST_DEV_STOP_MARKER"
	if path := os.Getenv(marker); path != "" {
		sig := make(chan os.Signal, 2)
		signal.Notify(sig, os.Interrupt)
		defer signal.Stop(sig)
		fmt.Println("ready")
		<-sig // A generation is still running after the first interrupt.
		<-sig
		fmt.Println("draining")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("cleanup completed"), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, tc := range []struct {
		name  string
		slow  bool
		force bool
	}{
		{name: "cleanup after second interrupt"},
		{name: "slow cleanup survives former deadline", slow: true},
		{name: "explicit force reaps blocked child", force: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "terminal")
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStopChildAllowsCancellationCleanup$")
			cmd.SysProcAttr = serverProcessAttrs
			cmd.Env = append(os.Environ(), marker+"="+path)
			release, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(out)
			if ready, err := reader.ReadString('\n'); err != nil || ready != "ready\n" {
				cancel()
				_ = cmd.Wait()
				t.Fatalf("child readiness %q: %v", ready, err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			force := make(chan struct{})
			stopped := make(chan struct{})
			const grace = 150 * time.Millisecond
			go func() {
				stopChild(cmd.Process, done, force, grace)
				close(stopped)
			}()
			defer func() {
				cancel()
				<-stopped
			}()
			if line, err := reader.ReadString('\n'); err != nil || line != "draining\n" {
				t.Fatalf("second interrupt acknowledgement %q: %v", line, err)
			}
			if tc.slow {
				select {
				case <-stopped:
					t.Fatal("child exited before cleanup was released")
				case <-time.After(2 * grace):
				}
			}
			if tc.force {
				close(force)
			} else if err := release.Close(); err != nil {
				t.Fatal(err)
			}
			<-stopped
			if ctx.Err() != nil {
				t.Fatalf("child needed the test timeout: %v", ctx.Err())
			}
			if tc.force {
				if status := cmd.ProcessState.Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGKILL {
					t.Fatalf("explicit force: child state %v", cmd.ProcessState)
				}
				return
			}
			contents, err := os.ReadFile(path)
			if err != nil || string(contents) != "cleanup completed" || !cmd.ProcessState.Success() {
				t.Fatalf("child state=%v, marker=%q, error=%v", cmd.ProcessState, contents, err)
			}
		})
	}
}

func TestShutdownDuringReload(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	for _, dir := range []string{"cmd/server", "internal", "bin"} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "")
	write("go.sum", "")
	// Substitute a local build that copies the current fixture as the server binary.
	write("bin/go", "#!/bin/sh\nexec cp -p cmd/server/fixture \"$3\"\n")
	t.Setenv("PATH", filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
	server := func(name string) string {
		return "#!/bin/sh\nname=" + name + "\n" + `trap 'echo draining-$name >> events' INT
echo started-$name >> events
while [ ! -f "release-$name" ]; do sleep 0.05; done
echo finished-$name >> events
`
	}
	write("cmd/server/fixture", server("one"))
	signals := make(chan os.Signal, 2)
	stopped := make(chan struct{})
	var runErr error
	go func() {
		runErr = run(signals, nil)
		close(stopped)
	}()
	t.Cleanup(func() {
		for range 2 {
			select {
			case signals <- os.Interrupt:
			default: // The watcher already has pending stop requests.
			}
		}
		select {
		case <-stopped:
		case <-time.After(10 * time.Second):
			t.Error("watcher failed to stop")
		}
	})
	await := func(sequence string) {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		for {
			data, err := os.ReadFile("events")
			if strings.Contains(string(data), sequence) {
				return
			}
			select {
			case <-stopped:
				t.Fatalf("watcher exited before %q: %v, events %q", sequence, runErr, data)
			case <-time.After(20 * time.Millisecond):
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %q: events %q, read error %v", sequence, data, err)
			}
		}
	}
	await("started-one\n")
	write("cmd/server/fixture", server("second"))
	await("draining-one\n")
	write("release-one", "")
	await("finished-one\nstarted-second\n")
	// If the watcher attempts a third start after shutdown, exec will fail.
	write("cmd/server/fixture", "invalid executable\n")
	await("draining-second\n")
	signals <- os.Interrupt
	await("draining-second\ndraining-second\n")
	write("release-second", "")
	select {
	case <-stopped:
		if runErr != nil {
			t.Fatalf("shutdown during reload: %v", runErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("watcher did not exit after the old server finished")
	}
	data, err := os.ReadFile("events")
	if err != nil || !strings.HasSuffix(string(data), "finished-second\n") {
		t.Fatalf("final child cleanup: events %q, read error %v", data, err)
	}
}
