// Command dev rebuilds the service on changes to its sources and embedded resources.
package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func version() ([32]byte, error) {
	h := sha256.New()
	record := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		info, e := entry.Info()
		if e == nil {
			fmt.Fprintf(h, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		}
		return e
	}
	for _, p := range []string{"cmd/server", "internal", "go.mod", "go.sum"} {
		if err := filepath.WalkDir(p, record); err != nil {
			return [32]byte{}, err
		}
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// The second interrupt cancels outstanding WebSocket generations. HTTP evals
// keep draining until they finish or the operator explicitly forces shutdown.
func stopChild(child *os.Process, done <-chan error, force <-chan struct{}, grace time.Duration) {
	nextInterrupt := time.After(grace)
drain:
	for {
		if err := child.Signal(os.Interrupt); err != nil {
			break // Fall back to Kill when interrupts cannot be delivered.
		}
		select {
		case <-done:
			return
		case <-force:
			break drain
		case <-nextInterrupt:
			nextInterrupt = nil // No timeout after the second interrupt.
		}
	}
	_ = child.Kill()
	<-done
}

func watch(ctx context.Context, force <-chan struct{}, args []string) error {
	dir, err := os.MkdirTemp("", "stc-dev-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var child *exec.Cmd
	var done chan error
	stop := func() {
		if child != nil {
			stopChild(child.Process, done, force, 3*time.Second)
			child = nil
			done = nil
		}
	}
	defer stop()
	var last [32]byte
	ticks := time.NewTicker(500 * time.Millisecond)
	defer ticks.Stop()
	for {
		sum, e := version()
		if e != nil {
			return e
		}
		if sum != last {
			last = sum
			bin := filepath.Join(dir, fmt.Sprintf("server-%x", sum[:8]))
			if runtime.GOOS == "windows" {
				bin += ".exe"
			}
			build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/server")
			build.Stdout = os.Stdout
			build.Stderr = os.Stderr
			if e := build.Run(); e == nil {
				previous := child
				stop()
				if previous != nil {
					_ = os.Remove(previous.Path)
				}
				if ctx.Err() != nil {
					return nil
				}
				proc := exec.Command(bin, args...)
				proc.Env = append(os.Environ(), "STC_DEV_LISTEN_ADDR_FILE="+filepath.Join(dir, "listen-addr"))
				proc.SysProcAttr = serverProcessAttrs
				proc.Stdout = os.Stdout
				proc.Stderr = os.Stderr
				if err := proc.Start(); err != nil {
					return err
				}
				child = proc
				done = make(chan error, 1)
				go func(ch chan<- error) { ch <- proc.Wait() }(done)
			} else if ctx.Err() == nil {
				log.Printf("Build failed, watching for edits: %v", e)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			child = nil
			return err
		case <-ticks.C:
		}
	}
}

func run(signals <-chan os.Signal, args []string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	force := make(chan struct{})
	exited := make(chan error, 1)
	go func() { exited <- watch(ctx, force, args) }()
	select {
	case err := <-exited:
		return err
	case <-signals:
		cancel()
	}
	select {
	case err := <-exited:
		return err
	case <-signals:
		close(force)
		return <-exited
	}
}

func main() {
	host := flag.String("host", "127.0.0.1", "listen address")
	port := flag.Int("port", 7001, "starting port")
	attempts := flag.Int("max-port-attempts", 1, "number of consecutive ports to try")
	flag.Parse()
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := run(signals, []string{"--host", *host, "--port", fmt.Sprint(*port), "--max-port-attempts", fmt.Sprint(*attempts)}); err != nil {
		log.Fatal(err)
	}
}
