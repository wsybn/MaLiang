package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/assets"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGenerationSocket(t *testing.T) {
	for _, tc := range []struct {
		name, mode, op string
		n, fail        int
		debug          bool
		streamReplay   bool
	}{
		{"create", "text", "create", 4, 0, true, false},
		{"update", "image", "update", 2, 1, false, false},
		{"all fail", "image", "create", 4, 4, false, false},
		{"missing video key", "video", "update", 2, 0, false, false},
		{"complete stream", "text", "create", 4, 0, false, true},
		{"stream error after output", "text", "create", 4, 4, false, true},
		{"typed failure after output", "text", "create", 4, 4, false, true},
		{"error after DONE", "text", "create", 4, 0, false, true},
		{"one stream fails", "text", "create", 4, 1, false, true},
		{"EOF before event boundary", "text", "create", 4, 4, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _, _ := sandboxDB(t)
			streamError, historyError := "fixture stopped", "openai.APIError: fixture stopped"
			if tc.name == "EOF before event boundary" {
				streamError = "Generation finished without producing any output."
				historyError = streamError
			}
			var requests atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/responses" {
					t.Errorf("unexpected upstream %s", r.URL.Path)
				}
				if int(requests.Add(1)) <= tc.fail {
					if tc.streamReplay {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"<html>partial"}`)
						if tc.name == "EOF before event boundary" {
							return
						}
						fmt.Fprintln(w)
						failure := `{"error":{"message":"fixture stopped","code":"fixture_failure"}}`
						if tc.name == "typed failure after output" {
							failure = `{"type":"response.failed","error":{"message":"fixture stopped","code":"fixture_failure"}}`
						}
						fmt.Fprintln(w, "data: "+failure)
						fmt.Fprintln(w)
						return
					}
					w.WriteHeader(400)
					io.WriteString(w, `{"error":{"message":"replay"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: "+`{"type":"response.output_text.delta","delta":"<html>generated</html>"}`+"\n\ndata: "+`{"type":"response.completed","response":{}}`+"\n\n")
				if tc.name == "error after DONE" {
					io.WriteString(w, "data: [DONE]\n\ndata: "+`{"error":{"message":"fixture stopped"}}`+"\n\n")
				}
			}))
			defer model.Close()
			db.Config.OpenAIBaseURL = model.URL + "/v1"
			db.Config.OpenAIKey = "fixture"
			db.Config.Debug = tc.debug
			db.Config.Reports = tc.streamReplay
			api := httptest.NewServer(CORS(NewMux(db, unavailable{})))
			defer api.Close()
			ws, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api.URL, "http")+"/generate-code", nil)
			if e != nil {
				t.Fatal(e)
			}
			defer ws.Close()
			ws.SetReadDeadline(time.Now().Add(15 * time.Second))
			q := map[string]any{"generatedCodeConfig": "html_css", "inputMode": tc.mode, "generationType": tc.op, "prompt": map[string]any{"text": "generate", "videos": []string{"data:video/mp4;base64,AA=="}}, "fileState": map[string]string{"content": "<html>initial</html>"}}
			if tc.streamReplay {
				delete(q, "fileState")
			}
			if e = ws.WriteJSON(q); e != nil {
				t.Fatal(e)
			}
			var kinds []string
			unique := map[int]bool{}
			terminal := map[int]string{}
			failures, successes, models := 0, 0, 0
			code := 1000
			for {
				var msg struct {
					Type, Value string
					Variant     int `json:"variantIndex"`
				}
				e = ws.ReadJSON(&msg)
				if e != nil {
					if c, ok := e.(*websocket.CloseError); ok {
						code = c.Code
						break
					}
					t.Fatal(e)
				}
				kinds = append(kinds, msg.Type)
				switch msg.Type {
				case "variantCount":
					if msg.Value != fmt.Sprint(tc.n) {
						t.Fatal(msg)
					}
				case "status":
					unique[msg.Variant] = true
				case "variantError":
					failures++
					terminal[msg.Variant] = "failed"
					if tc.streamReplay && msg.Value != streamError {
						t.Errorf("variant %d: got error %q", msg.Variant, msg.Value)
					}
				case "variantComplete":
					successes++
					terminal[msg.Variant] = "completed"
				case "variantModels":
					models++
				}
			}
			if len(kinds) == 0 || kinds[0] != "variantCount" || len(unique) != tc.n {
				t.Fatal(kinds)
			}
			if tc.mode == "video" {
				if code != 4332 || requests.Load() != 0 {
					t.Fatal(code, requests.Load())
				}
				return
			}
			wantCode := 1000
			if tc.fail == tc.n {
				wantCode = 4332
			}
			if failures != tc.fail || successes != tc.n-tc.fail || (models == 1) != tc.debug || code != wantCode {
				t.Fatal(kinds, code)
			}
			if tc.streamReplay {
				rows, err := db.Query("SELECT variant_index, status, error, run_dir FROM runs")
				if err != nil || len(rows) != tc.n || len(terminal) != tc.n {
					t.Fatalf("rows=%v terminal=%v error=%v", rows, terminal, err)
				}
				for _, row := range rows {
					variant := int(row["variant_index"].(int64))
					if row["status"] != terminal[variant] {
						t.Fatalf("variant %d: history=%v, socket=%q", variant, row["status"], terminal[variant])
					}
					html, err := os.ReadFile(filepath.Join(row["run_dir"].(string), "final.html"))
					if terminal[variant] == "failed" {
						if row["error"] != historyError {
							t.Errorf("variant %d: history error=%q", variant, row["error"])
						}
						if !os.IsNotExist(err) {
							t.Errorf("failed variant %d: final.html exists or cannot be inspected: %v", variant, err)
						}
					} else if err != nil || string(html) != "<html>generated</html>" {
						t.Errorf("variant %d: final.html=%q error=%v", variant, html, err)
					}
				}
			}
		})
	}
}
func TestClientCancellation(t *testing.T) {
	t.Run("4333", func(t *testing.T) { testClientCancellation(t, true) })
	t.Run("disconnect", func(t *testing.T) { testClientCancellation(t, false) })
}

func testClientCancellation(t *testing.T, sendClose bool) {
	db, _, _ := sandboxDB(t)
	started := make(chan struct{}, 4)
	finished := make(chan struct{}, 4)
	stop := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-stop:
		}
		finished <- struct{}{}
	}))
	defer up.Close()
	defer close(stop)
	db.Config.OpenAIKey = "test"
	db.Config.OpenAIBaseURL = up.URL
	server := httptest.NewServer(NewMux(db, unavailable{}))
	defer server.Close()
	ws, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/generate-code", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ws.Close()
	if e = ws.WriteJSON(map[string]any{"generatedCodeConfig": "html_css", "inputMode": "text", "prompt": map[string]string{"text": "cancel"}}); e != nil {
		t.Fatal(e)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no request")
	}
	if sendClose {
		ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4333, ""), time.Now().Add(time.Second))
	}
	ws.Close()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("model request did not cancel")
	}
}

func TestShutdownWhileWaitingForFirstMessage(t *testing.T) {
	db, _, _ := sandboxDB(t)
	mux := NewMux(db, unavailable{})
	server := httptest.NewServer(mux)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/generate-code"
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	mux.BeginShutdown()
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := ws.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseServiceRestart) {
		t.Fatalf("idle socket: %v", err)
	}
	done := make(chan struct{})
	go func() { mux.WaitGenerations(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not release the initial read")
	}
	conn, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if err == nil {
		conn.Close()
		t.Fatal("accepted another generation during shutdown")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("late upgrade: %v (%v)", resp, err)
	}
	resp.Body.Close()
}

type screenshotTransport func(*http.Request) (*http.Response, error)

func (f screenshotTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestScreenshotOne(t *testing.T) {
	b, e := os.ReadFile("../../testdata/parity/screenshot-urls.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []struct{ Input, Want, Error string }
	if e = json.Unmarshal(b, &cases); e != nil {
		t.Fatal(e)
	}
	for _, row := range cases {
		got, e := normalizeURL(row.Input)
		if got != row.Want || (e != nil) != (row.Error != "") || (e != nil && e.Error() != row.Error) {
			t.Fatal(row, got, e)
		}
	}
	png, e := os.ReadFile(filepath.Join("../../testdata/parity", "reference.png"))
	if e != nil {
		t.Fatal(e)
	}
	client := &http.Client{Transport: screenshotTransport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.URL.Host != "api.screenshotone.com" || q.Get("url") != "https://example.test" || q.Get("access_key") != "test" || q.Get("viewport_width") != "1280" || q.Get("viewport_height") != "832" || q.Get("full_page") != "true" {
			t.Error("screenshot parameters")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(png)))}, nil
	})}
	got, e := captureURL(context.Background(), client, "https://example.test", "test")
	if e != nil || got != assets.DataURL(png, "image/png") {
		t.Fatal(e)
	}
}
