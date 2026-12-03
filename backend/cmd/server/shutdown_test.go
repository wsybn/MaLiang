package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/httpapi"
	"screenshot-to-code/backend/internal/storage"
)

// The child runs the native listener and signal handler against its own index.
// Its first stdout line tells the parent which ephemeral port it acquired.
func TestShutdownServerChild(t *testing.T) {
	root := os.Getenv("STC_TEST_SHUTDOWN_ROOT")
	if root == "" {
		t.Skip("subprocess fixture")
	}
	db, err := storage.Open(config.Config{LogsDir: root, Assets: filepath.Join(root, "assets"),
		Reports: true, OpenAIKey: "fixture", OpenAIBaseURL: os.Getenv("STC_TEST_SHUTDOWN_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ln, err := listen("127.0.0.1", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(ln.Addr())
	if err := serve(ln, httpapi.NewMux(db, nil)); err != nil {
		t.Fatal(err)
	}
}

func startShutdownServer(t *testing.T, root, model string) (*exec.Cmd, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestShutdownServerChild$")
	cmd.Env = append(os.Environ(), "STC_TEST_SHUTDOWN_ROOT="+root, "STC_TEST_SHUTDOWN_MODEL="+model)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	})
	reader := bufio.NewReader(stdout)
	addr, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("child listener: %v", err)
	}
	go io.Copy(io.Discard, reader)
	return cmd, strings.TrimSpace(addr)
}

func TestGenerationSurvivesServerShutdown(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("requires Unix process signals")
	}
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "finish after SIGTERM", true: "cancel on second signal"}[force], func(t *testing.T) {
			release := make(chan struct{})
			finish := sync.OnceFunc(func() { close(release) })
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"<html>partial"}`+"\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-release:
					fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"</html>"}`+"\n\ndata: "+`{"type":"response.completed","response":{}}`+"\n\n")
				case <-r.Context().Done():
				}
			}))
			defer model.Close()
			defer finish()
			root := t.TempDir()
			child, addr := startShutdownServer(t, root, model.URL+"/v1")
			ws, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/generate-code", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			ws.SetReadDeadline(time.Now().Add(15 * time.Second))
			if err := ws.WriteJSON(map[string]any{"generatedCodeConfig": "html_css", "inputMode": "text", "prompt": map[string]string{"text": "generate"}}); err != nil {
				t.Fatal(err)
			}
			seen := map[int]bool{}
			for len(seen) < 4 {
				var e struct {
					Type    string
					Variant int `json:"variantIndex"`
				}
				if err := ws.ReadJSON(&e); err != nil {
					t.Fatal(err)
				}
				if e.Type == "assistant" {
					seen[e.Variant] = true
				}
			}
			ids := checkShutdownHistory(t, addr, "running")
			if err := child.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			for {
				_, _, err := ws.ReadMessage()
				if err != nil {
					if !websocket.IsCloseError(err, websocket.CloseServiceRestart) {
						t.Fatalf("restart frame: %v", err)
					}
					break
				}
			}
			want := "completed"
			if force {
				want = "failed"
				if err := child.Process.Signal(os.Interrupt); err != nil {
					t.Fatal(err)
				}
			} else {
				finish()
			}
			if err := child.Wait(); err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			restarted, addr := startShutdownServer(t, root, model.URL+"/v1")
			for _, id := range checkShutdownHistory(t, addr, want) {
				if !slices.Contains(ids, id) {
					t.Fatalf("unexpected run %q after restart", id)
				}
			}
			if err := restarted.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err := restarted.Wait(); err != nil {
				t.Fatalf("idle shutdown: %v", err)
			}
		})
	}
}

func checkShutdownHistory(t *testing.T, addr, want string) []string {
	t.Helper()
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/agent-runs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var history struct {
		Runs []struct {
			ID          string  `json:"run_id"`
			Status      string  `json:"status"`
			Error       string  `json:"error"`
			CompletedAt *string `json:"completed_at"`
		} `json:"runs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&history); err != nil || len(history.Runs) != 4 {
		t.Fatalf("history: %+v, %v", history, err)
	}
	var ids []string
	for _, run := range history.Runs {
		if run.Status != want || (want == "running") != (run.CompletedAt == nil) || run.CompletedAt != nil && *run.CompletedAt == "" {
			t.Fatalf("run %+v, expected %s", run, want)
		}
		if want == "failed" && run.Error != "asyncio.exceptions.CancelledError" {
			t.Errorf("run %s: history error = %q", run.ID, run.Error)
		}
		ids = append(ids, run.ID)
	}
	return ids
}
