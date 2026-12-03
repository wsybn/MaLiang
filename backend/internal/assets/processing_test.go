package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/genai"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestCropAndSourceOrder(t *testing.T) {
	raw, e := os.ReadFile("../../testdata/parity/reference.png")
	if e != nil {
		t.Fatal(e)
	}
	urls := []string{"bad", DataURL(raw, "image/png")}
	ctx := context.Background()
	sources := Sources(ctx, urls, genai.PartMediaResolutionLevelMediaResolutionUltraHigh)
	if len(sources) != 1 || sources[0].Index != 2 || sources[0].Part.InlineData.MIMEType != "image/png" {
		t.Fatal(sources)
	}
	names := make([]string, 27)
	for i := range names {
		names[i] = fmt.Sprint("icon ", i)
	}
	var mu sync.Mutex
	seen := map[int]int{}
	detect := func(ctx context.Context, images []SourceImage, q []AssetQuery) ([]Detection, BatchMetrics, error) {
		mu.Lock()
		seen[len(q)]++
		mu.Unlock()
		var rows []Detection
		for i := len(q) - 1; i >= 0; i-- {
			if q[i].ID == "asset-0027" {
				continue
			}
			index := images[0].Index
			rows = append(rows, Detection{ID: q[i].ID, Image: &index, Box: []float64{900, 500, -1, 1001}})
		}
		return rows, BatchMetrics{}, nil
	}
	result, e := Extract(ctx, sources, names, detect)
	if e != nil || len(result.Assets) != 27 || result.Error == "" || !reflect.DeepEqual(seen, map[int]int{25: 1, 2: 1}) {
		t.Fatal(e, seen, len(result.Assets))
	}
	for i, v := range result.Assets {
		if v.Description != names[i] {
			t.Fatal(i)
		}
		if i == 26 {
			if v.Status != "missing" {
				t.Fatal(v)
			}
			continue
		}
		img, e := png.Decode(bytes.NewReader(v.PNG))
		if e != nil || img.Bounds().Size() != image.Pt(8, 8) || !reflect.DeepEqual(v.Box, []float64{0, 500, 900, 1000}) {
			t.Fatal(i, v.Box, e)
		}
	}
	none, e := Extract(ctx, nil, names, detect)
	if e != nil || none.Error == "" {
		t.Fatal(none, e)
	}
}
func TestImageOrientation(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		size       image.Point
	}{{"orientation.jpg", "image/jpeg", image.Pt(2, 4)}, {"reference.heif", "image/heif", image.Pt(3, 2)}} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mime == "image/heif" {
				if _, e := exec.LookPath("heif-dec"); e != nil {
					if _, e = exec.LookPath("heif-convert"); e != nil {
						t.Skip("libheif decoder unavailable")
					}
				}
			}
			b, e := os.ReadFile("../../testdata/parity/" + tc.name)
			if e != nil {
				t.Fatal(e)
			}
			rows := Sources(context.Background(), []string{DataURL(b, tc.mime)}, genai.PartMediaResolutionLevelMediaResolutionHigh)
			if len(rows) != 1 || rows[0].Pixels.Bounds().Size() != tc.size {
				t.Fatal("display size", tc.size)
			}
			m, e := png.Decode(bytes.NewReader(rows[0].Part.InlineData.Data))
			if e != nil || m.Bounds().Size() != tc.size {
				t.Fatal(e)
			}
		})
	}
}
func TestAssetPersistenceAndProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "http://localhost", nil)
	r.Header.Set("X-Forwarded-Host", "example.test, second")
	r.Header.Set("X-Forwarded-Proto", "https")
	if RequestBase(r) != "https://example.test" {
		t.Fatal(RequestBase(r))
	}
	store := NewStore(t.TempDir(), "http://localhost:7001")
	store.Temporary = t.TempDir()
	url := DataURL([]byte("pixel"), "image/png")
	id, e := store.Stage(url)
	if e != nil || id != "tmp_asset_"+digest([]byte("pixel")) {
		t.Fatal(id, e)
	}
	saved, e := store.Promote(id)
	if e != nil {
		t.Fatal(e)
	}
	if store.Inline(saved.URL) != url {
		t.Fatal(saved)
	}
	if err := os.WriteFile(filepath.Join(store.Temporary, id+".json"), []byte(`{"asset_base_url":"https://previous.example"}`), 0600); err != nil {
		t.Fatal(err)
	}
	legacy, err := store.Promote(id)
	if err != nil || legacy.MIME != "image/png" || !strings.HasPrefix(legacy.URL, "https://previous.example/local-assets/") {
		t.Fatal(legacy, err)
	}
	for _, raw := range []string{"https://cdn.example/a.png", url, "http://localhost/local-assets/missing.png"} {
		if store.Inline(raw) != raw {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"data:text/plain;base64,Yg==", "data:image/png;base64,#", "data:image/unknown;base64,Yg=="} {
		if id, _ := store.Stage(raw); id != "" {
			t.Fatal(id)
		}
	}
	if _, e = store.ReadLocal("../outside"); e == nil {
		t.Fatal("unexpected local read")
	}
	if _, e = os.Stat(filepath.Join(store.Directory, "asset_"+digest([]byte("pixel"))+".png")); e != nil {
		t.Fatal(e)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestReplicateLifecycle(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		kind, output string
		success      bool
	}{{"z_image_turbo", `"https://img.test/a.png"`, true}, {"flux_2_klein", `{"url":"https://img.test/a.png"}`, true}, {"edit", `[{"url":"https://img.test/a.png"}]`, true}, {"remove", `["https://img.test/a.png"]`, true}, {"remove", `42`, false}} {
		var calls int
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Authorization") != "Bearer demo" || r.URL.Host != "api.replicate.com" {
				t.Fatal(r.Header, r.URL.Host)
			}
			raw := `{"id":"fixture"}`
			if calls == 1 {
				var args map[string]any
				if json.NewDecoder(r.Body).Decode(&args) != nil || args["input"] == nil || r.Method != "POST" {
					t.Fatal(args)
				}
			} else {
				if !strings.HasSuffix(r.URL.Path, "/predictions/fixture") || r.Method != "GET" {
					t.Fatal(r.URL)
				}
				raw = `{"status":"succeeded","output":` + tc.output + "}"
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw)), Header: http.Header{}}, nil
		})}
		rep := Replicate{Key: "demo", Client: client}
		var out string
		var err error
		switch tc.kind {
		case "edit":
			out, err = rep.Edit(ctx, "modify", []string{"a", "b"}, "1:1")
		case "remove":
			out, err = rep.Remove(ctx, "image")
		default:
			out, err = rep.Generate(ctx, "create", tc.kind)
		}
		if calls != 2 || (err == nil) != tc.success || (tc.success && out != "https://img.test/a.png") {
			t.Fatal(tc, out, err)
		}
	}
}

func TestGeminiDetectionContract(t *testing.T) {
	image, err := os.ReadFile("../../testdata/parity/reference.png")
	if err != nil {
		t.Fatal(err)
	}
	sources := Sources(t.Context(), []string{DataURL(image, "image/png")}, genai.PartMediaResolutionLevelMediaResolutionUltraHigh)
	items := []AssetQuery{{"asset-0001", "logo"}, {"asset-0002", "title"}}
	const body = `{"detections":[{"request_id":"asset-0002","image_index":1,"box_2d":[1,2,3,4]},{"request_id":"asset-0001","image_index":null,"box_2d":null}]}`
	fence := strings.Repeat("\x60", 3)
	for _, reply := range []string{body, fence + "json\n" + body + "\n" + fence} {
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				return nil, err
			}
			cfg, _ := payload["generationConfig"].(map[string]any)
			raw, _ := json.Marshal(payload["contents"])
			if !strings.Contains(r.URL.Path, "v1alpha/models/gemini-3.6-flash") || cfg["responseJsonSchema"] == nil || cfg["responseMimeType"] != "application/json" || !bytes.Contains(raw, []byte("asset-0002")) || !bytes.Contains(raw, []byte("inlineData")) {
				return nil, fmt.Errorf("unexpected Gemini request: %s", r.URL.Path)
			}
			response, _ := json.Marshal(map[string]any{"responseId": "fixture", "candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]string{"text": reply}}}}}})
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(response))}, nil
		})}
		rows, metrics, err := GeminiDetector("fixture-key", client)(t.Context(), sources, items)
		if err != nil || metrics.ResponseID != "fixture" {
			t.Fatal(metrics, err)
		}
		if reply == body {
			if len(rows) != 2 || rows[0].ID != "asset-0002" || rows[1].Image != nil {
				t.Fatal(rows)
			}
		} else if len(rows) != 0 {
			t.Fatal(rows)
		}
	}
}
