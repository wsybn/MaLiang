package generation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/codegen"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/storage"
	"slices"
	"strings"
	"testing"
)

func TestExtractionSources(t *testing.T) {
	still := "data:image/png;base64,aW1hZ2U="
	for _, media := range [][]string{{still}, {"data:video/mp4;base64,dmlkZW8="}, {"data:video/webm;base64,dmlkZW8=", still}} {
		got := stillImages([]model.Message{model.UserMedia("image or video", media)})
		if slices.Contains(media, still) {
			if !slices.Equal(got, []string{still}) {
				t.Fatal(got)
			}
		} else if len(got) != 0 {
			t.Fatal(got)
		}
	}
}

type probe bool

func (p probe) Available() bool { return bool(p) }
func (probe) Capture(context.Context, string, string, bool) ([]byte, error) {
	return nil, errors.New("unexpected capture")
}
func TestVariantToolAvailability(t *testing.T) {
	db, err := storage.Open(config.Config{Assets: t.TempDir(), LogsDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, tc := range []struct {
		key                     string
		enabled, preview, video bool
	}{
		{"gemini-fixture", true, true, false}, {"", true, false, false}, {"gemini-fixture", false, false, false}, {"gemini-fixture", true, true, true},
	} {
		captured := make(chan []string, 1)
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct{ Tools []struct{ Name string } }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			var names []string
			for _, tool := range body.Tools {
				names = append(names, tool.Name)
			}
			captured <- names
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+`{"type":"response.output_text.delta","delta":"<html>sample</html>"}`+"\n\ndata: "+`{"type":"response.completed","response":{}}`+"\n\n")
		}))
		kind := "image/png"
		if tc.video {
			kind = "video/mp4"
		}
		messages := []model.Message{{Role: "system", Text: "test"}, model.UserMedia("test", []string{"data:" + kind + ";base64,YQ=="})}
		q := Request{OpenAIKey: "replay", OpenAIBase: up.URL, GeminiKey: tc.key, ExtractAssets: tc.enabled}
		service := Service{DB: db, Browser: probe(tc.preview)}
		_, err := service.Variant(t.Context(), q, messages, "deepseek-flash", assets.NewStore(db.Config.Assets, ""), storage.RunInfo{}, nil)
		up.Close()
		if err != nil {
			t.Fatal(err)
		}
		names := <-captured
		if slices.Contains(names, "extract_assets") != (tc.key != "" && tc.enabled && !tc.video) || slices.Contains(names, "screenshot_preview") != tc.preview {
			t.Fatal(tc, names)
		}
	}
}

func TestRequestCompatibility(t *testing.T) {
	if _, err := BuildPrompt(Request{Stack: "html_css", Operation: "create", Mode: "unknown"}); err == nil {
		t.Fatal("unsupported input mode")
	}
	raw := map[string]any{"generatedCodeConfig": "html_tailwind", "inputMode": "image", "designSystem": "  design ", "history": []any{"bad", map[string]any{"role": "tool"}, map[string]any{"role": "user", "images": []any{"a", true, "b"}}, map[string]any{"role": "assistant", "text": 27}}}
	cfg := config.Config{ReplicateKey: "server-r", GeminiKey: "server-g"}
	q, e := Parse(raw, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if !q.ExtractAssets || !q.GenerateImages || q.Design != "design" || q.Count() != 4 || q.GeminiKey != "server-g" || q.ReplicateKey != "server-r" || len(q.History) != 2 || strings.Join(q.History[0].Images, ",") != "a,b" || q.History[1].Text != "" {
		t.Fatal(q)
	}
	raw["generationType"] = "update"
	raw["history"] = nil
	raw["isAssetExtractionEnabled"] = false
	raw["geminiApiKey"] = "browser-g"
	raw["replicateApiKey"] = "browser-r"
	raw["fileState"] = map[string]any{"content": "<html>old</html>"}
	raw["prompt"] = map[string]any{"text": "short", "fullText": "selected element", "images": []any{"data:image/png;base64,YQ=="}}
	q, e = Parse(raw, cfg)
	if e != nil || q.Count() != 2 || q.ExtractAssets || q.GeminiKey != "browser-g" || q.ReplicateKey != "browser-r" {
		t.Fatal(q, e)
	}
	store := assets.NewStore(t.TempDir(), "http://localhost")
	store.Temporary = t.TempDir()
	if e = q.AttachUploadedIDs(store); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(q.Prompt.Text, "tmp_asset_") || len(q.Prompt.Images) != 1 {
		t.Fatal(q.Prompt)
	}
	for _, full := range []string{"selected element", "  "} {
		q.Prompt.FullText = full
		msgs, e := BuildPrompt(q)
		if e != nil {
			t.Fatal(e)
		}
		want := "short"
		if strings.TrimSpace(full) != "" {
			want = full
		}
		b, _ := json.Marshal(msgs)
		if !strings.Contains(string(b), want) {
			t.Fatal(want)
		}
	}
	q.File.Content = ""
	if _, e := BuildPrompt(q); e == nil {
		t.Fatal("missing snapshot")
	}
	q.History = []Turn{{Role: "assistant"}}
	if _, e := BuildPrompt(q); e == nil {
		t.Fatal("missing user")
	}
}
func TestPromptDiagnostics(t *testing.T) {
	var want map[string]string
	fixture(t, "summary", &want)
	messages := []model.Message{{Role: "system", Text: "A simple system message"}, {Role: "assistant", Text: "<html> " + strings.Repeat("x", 355) + " </html>"}, model.UserMedia("change the heading", []string{"image"})}
	for k, v := range map[string]string{"truncated": PromptSummary(messages, true), "full": PromptSummary(messages, false), "preview": PromptPreview(messages, 120)} {
		if v != want[k] {
			t.Errorf("%s: %q", k, v)
		}
		box := frame("PROMPT SUMMARY", v, 80)
		if !strings.Contains(box, "PROMPT SUMMARY") || !strings.HasSuffix(box, "┘\n") {
			t.Error(box)
		}
	}
}
func TestBabelReference(t *testing.T) {
	var cases []struct{ Input, Want string }
	fixture(t, "babel", &cases)
	for _, c := range cases {
		if got := codegen.NormalizeBabel(c.Input); got != c.Want {
			t.Fatalf("%s: %s", c.Input, got)
		}
	}
}
