package providers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"screenshot-to-code/backend/internal/agent"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/httpapi"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
)

func TestOpenAIHeaderTimeoutDiagnostics(t *testing.T) {
	for _, protocol := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(protocol, func(t *testing.T) {
			gateway := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Proto != protocol {
					t.Errorf("upstream protocol = %s, want %s", r.Proto, protocol)
				}
				io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
			}))
			gateway.EnableHTTP2 = protocol == "HTTP/2.0"
			gateway.StartTLS()
			defer gateway.Close()
			transport := gateway.Client().Transport.(*http.Transport)
			transport.ResponseHeaderTimeout = 100 * time.Millisecond
			providers.UseOpenAITransportForTest(t, transport)

			db, err := storage.Open(config.Config{LogsDir: t.TempDir(), Assets: t.TempDir(), Reports: true, OpenAIKey: "fixture", OpenAIBaseURL: gateway.URL + "/v1"})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			api := httptest.NewServer(httpapi.NewMux(db, nil))
			defer api.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api.URL, "http")+"/generate-code", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			ws.SetReadDeadline(time.Now().Add(15 * time.Second))
			if err := ws.WriteJSON(map[string]any{"inputMode": "text", "generatedCodeConfig": "html_css", "prompt": map[string]string{"text": "render"}}); err != nil {
				t.Fatal(err)
			}
			var failures [4]int
			for {
				var event agent.Event
				err := ws.ReadJSON(&event)
				if websocket.IsCloseError(err, 4332) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if event.Type == "variantError" {
					if event.Variant < 0 || event.Variant >= len(failures) {
						t.Fatalf("unexpected variant %d", event.Variant)
					}
					failures[event.Variant]++
					if event.Value != "Request timed out." {
						t.Errorf("variantError[%d] = %q", event.Variant, event.Value)
					}
				}
			}
			if failures != [4]int{1, 1, 1, 1} {
				t.Errorf("variantError counts = %v", failures)
			}
			rows, err := db.Query("SELECT variant_index, status, error FROM runs ORDER BY variant_index")
			if err != nil || len(rows) != len(failures) {
				t.Fatalf("history rows = %v, err = %v", rows, err)
			}
			for i, row := range rows {
				if row["variant_index"] != int64(i) || row["status"] != "failed" || row["error"] != "openai.APITimeoutError: Request timed out." {
					t.Errorf("history[%d] = %v", i, row)
				}
			}
		})
	}
}
