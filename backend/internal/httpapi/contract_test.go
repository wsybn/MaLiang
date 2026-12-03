package httpapi

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type unavailable struct{}

func (unavailable) Available() bool { return false }
func (unavailable) Capture(context.Context, string, string, bool) ([]byte, error) {
	return nil, fmt.Errorf("unavailable")
}
func sandboxDB(t *testing.T) (*storage.Database, string, []byte) {
	t.Helper()
	root := t.TempDir()
	png, err := os.ReadFile("../../testdata/parity/reference.png")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"assets/screen.png": png, "evals/inputs/screen.png": png, "evals/sets/demo/inputs/screen.png": png, "evals/sets/demo/manifest.json": []byte(`{"display_name":"Demo","created_at":"2020-01-01T00:00:00","notes":""}`), "evals/results/round/screen_0.html": []byte("<p>baseline</p>")}
	for name, b := range files {
		p := filepath.Join(root, name)
		if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, b, 0644); e != nil {
			t.Fatal(e)
		}
	}
	db, e := storage.Open(config.Config{Assets: filepath.Join(root, "assets"), DesignFile: filepath.Join(root, "design-systems.json"), EvalDir: filepath.Join(root, "evals"), LogsDir: filepath.Join(root, "run_logs")})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(db.Close)
	return db, root, png
}
func TestPythonHTTPContract(t *testing.T) {
	db, root, _ := sandboxDB(t)
	handler := CORS(NewMux(db, unavailable{}))
	raw, err := os.ReadFile("../../testdata/parity/http.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Method, Path, Type string
		Query              map[string]string
		Status             int
		Body               json.RawMessage
		Expected           any
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		t.Run(row.Method+" "+row.Path, func(t *testing.T) {
			query := url.Values{}
			for k, v := range row.Query {
				query.Set(k, strings.ReplaceAll(v, "$ROOT", root))
			}
			req := httptest.NewRequest(row.Method, row.Path+"?"+query.Encode(), bytes.NewReader(row.Body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != row.Status || w.Header().Get("Content-Type") != row.Type {
				t.Fatalf("got %d %s %s; expected %d %s", w.Code, w.Header().Get("Content-Type"), w.Body, row.Status, row.Type)
			}
			var got any
			switch row.Type {
			case "application/json":
				b := strings.ReplaceAll(w.Body.String(), filepath.ToSlash(root), "$ROOT")
				if err := json.Unmarshal([]byte(b), &got); err != nil {
					t.Fatal(err)
				}
				if row.Path == "/output_folders" {
					for _, v := range got.([]any) {
						m := v.(map[string]any)
						if _, ok := m["modified_time"].(float64); !ok {
							t.Fatal("missing timestamp")
						}
						m["modified_time"] = "$mtime"
					}
				}
			case "image/png":
				got = base64.StdEncoding.EncodeToString(w.Body.Bytes())
			default:
				got = w.Body.String()
			}
			if !reflect.DeepEqual(got, row.Expected) {
				t.Errorf("got %#v\nwant %#v", got, row.Expected)
			}
		})
	}
}

func postRawJSON(handler http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestHistoryImagesAfterRestart(t *testing.T) {
	db, _, png := sandboxDB(t)
	db.Config.Reports = true
	const origin = "http://127.0.0.2:8181"
	const nested = "/thumbnail?src=" + origin + "/local-assets/version.png?v=2"
	for _, name := range []string{"plain.png", "version.png", "anchor.png", "layer.png"} {
		if err := os.WriteFile(filepath.Join(db.Config.Assets, name), png, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const layered = "linear-gradient(#fff0,#0008),url("
	backgrounds := []struct{ prefix, original, archived string }{
		{"#hero{background:url(", "/local-assets/screen.png?v=2", "assets/screen.png?v=2"},
		{"#banner{color:#aaa;background:URL(", "/local-assets/screen.png#preview", "assets/screen.png#preview"},
		{"#layer{background:" + layered, "/local-assets/layer.png?v=3", "assets/layer.png?v=3"},
		{"#thumb{background:" + layered, nested, nested},
	}
	var css strings.Builder
	for _, bg := range backgrounds {
		css.WriteString(bg.prefix + bg.original + ")}")
	}
	page := `<body><style>` + css.String() + `</style><img src="/local-assets/plain.png"/><img src="/local-assets/version.png?v=2"/><img src="` + origin +
		`/local-assets/anchor.png#preview"/><img src="/local-assets/version.png?v=2&amp;size=(1)#preview"/><img src="` + nested + `"/></body>`
	run := db.Start(storage.RunInfo{Entry: "websocket", AssetBaseURL: origin}, model.Spec{}, nil)
	run.End(t.Context(), page, nil)
	db.Close()
	if err := os.Rename(db.Config.Assets, db.Config.Assets+"-offline"); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(db.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	mux := http.NewServeMux()
	mux.Handle("/", NewMux(reopened, unavailable{}))
	mux.HandleFunc("GET /thumbnail", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("src") != origin+"/local-assets/version.png?v=2" {
			http.NotFound(w, r)
			return
		}
		w.Write(png)
	})
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/local-assets/version.png?v=2"); w.Code != 404 {
		t.Fatalf("original asset status = %d", w.Code)
	}
	output := &url.URL{Path: "/agent-runs/" + run.ID + "/output"}
	w := get(output.Path)
	var doc struct {
		Style  string `xml:"style"`
		Images []struct {
			Src string `xml:"src,attr"`
		} `xml:"img"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &doc); err != nil || w.Code != 200 {
		t.Fatalf("history output: status %d, parse error %v", w.Code, err)
	}
	rules := strings.Split(strings.TrimSuffix(doc.Style, ")}"), ")}")
	if len(rules) != len(backgrounds) {
		t.Fatalf("archived CSS = %q", doc.Style)
	}
	for i, bg := range backgrounds {
		src, ok := strings.CutPrefix(rules[i], bg.prefix)
		if !ok || src != bg.archived {
			t.Errorf("archived background = %q, want %q", rules[i], bg.prefix+bg.archived)
		}
		ref, err := output.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if w := get(ref.RequestURI()); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), png) {
			t.Errorf("background %q after restart: status %d, original PNG returned = %t", src, w.Code, bytes.Equal(w.Body.Bytes(), png))
		}
	}
	want := []string{"assets/plain.png", "assets/version.png?v=2", "assets/anchor.png#preview", "assets/version.png?v=2&size=(1)#preview", nested}
	if len(doc.Images) != len(want) {
		t.Fatalf("got %d image references, want %d", len(doc.Images), len(want))
	}
	for i, image := range doc.Images {
		if image.Src != want[i] {
			t.Errorf("image %d reference = %q, want %q", i, image.Src, want[i])
		}
		ref, err := output.Parse(image.Src)
		if err != nil {
			t.Fatal(err)
		}
		if w := get(ref.RequestURI()); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), png) {
			t.Errorf("history image %q: status %d, original PNG returned = %t", image.Src, w.Code, bytes.Equal(w.Body.Bytes(), png))
		}
	}
}

func TestLocalAssetConditionalGET(t *testing.T) {
	db, _, png := sandboxDB(t)
	handler := NewMux(db, unavailable{})
	get := func(tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/local-assets/screen.png", nil)
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	// Tags captured from Starlette for the same 98-byte fixture.
	for _, tc := range []struct {
		nanos int64
		tag   string
	}{
		{0, `"e79bde887a92990dc20dc363d5374f2f"`},
		{125000000, `"43d27577916e1d484c365544b1ec1437"`},
	} {
		mtime := time.Unix(1750000000, tc.nanos)
		if err := os.Chtimes(filepath.Join(db.Config.Assets, "screen.png"), mtime, mtime); err != nil {
			t.Fatal(err)
		}
		for _, header := range []string{"", `"stale"`} {
			if w := get(header); w.Code != 200 || w.Header().Get("ETag") != tc.tag || !bytes.Equal(w.Body.Bytes(), png) {
				t.Errorf("If-None-Match %q: status %d, ETag %q, length %d", header, w.Code, w.Header().Get("ETag"), w.Body.Len())
			}
		}
		if w := get(tc.tag); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tc.tag {
			t.Errorf("matching ETag: status %d, ETag %q, length %d", w.Code, w.Header().Get("ETag"), w.Body.Len())
		}
	}
}

func TestTruncatedJSONPosition(t *testing.T) {
	db, _, _ := sandboxDB(t)
	handler := NewMux(db, unavailable{})
	for _, tc := range []struct {
		body, message string
		position      int
	}{
		{`  {"中": `, "Expecting value", 8},
		{`{"列表":[0, `, "Expecting value", 10},
		{`  {"😀": [`, "Expecting value", 9},
		{` {"中":1,  `, "Expecting property name enclosed in double quotes", 10},
		{`{"中":1  `, "Expecting ',' delimiter", 8},
		{` {"中"  `, "Expecting ':' delimiter", 7},
	} {
		t.Run(tc.body, func(t *testing.T) {
			want := fmt.Sprintf(`{"detail":[{"type":"json_invalid","loc":["body",%d],"msg":"JSON decode error","input":{},"ctx":{"error":%q}}]}`, tc.position, tc.message)
			requireJSONResponse(t, postRawJSON(handler, "/openai-input-compare", tc.body), 422, want)
		})
	}
}

func requireJSONResponse(t *testing.T, w *httptest.ResponseRecorder, status int, expected string) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("got %d %s: %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	var got, want any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %s\nwant %s", w.Body, expected)
	}
}

func TestObjectTrailingComma(t *testing.T) {
	db, _, _ := sandboxDB(t)
	handler := NewMux(db, unavailable{})
	const path = "/api/design-systems"
	const objectError = "Expecting property name enclosed in double quotes"
	for _, tc := range []struct {
		name, body string
		position   int
	}{
		{"original", `{"name":"screen",}`, 17},
		{"nested", `{"outer":{"other":1,}}`, 20},
		{"unicode and whitespace", `  {"名称":"按钮", }`, 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := fmt.Sprintf(`{"detail":[{"type":"json_invalid","loc":["body",%d],"msg":"JSON decode error","input":{},"ctx":{"error":%q}}]}`, tc.position, objectError)
			requireJSONResponse(t, postRawJSON(handler, path, tc.body), 422, want)
		})
	}
	t.Run("array trailing comma", func(t *testing.T) {
		w := postRawJSON(handler, path, `{"items":[1,]}`)
		var response struct {
			Detail []struct {
				Type string
				Ctx  map[string]string
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if w.Code != 422 || len(response.Detail) != 1 || response.Detail[0].Type != "json_invalid" {
			t.Fatalf("unexpected response %d: %s", w.Code, w.Body)
		}
		if message := response.Detail[0].Ctx["error"]; message == "" || message == objectError {
			t.Fatalf("unexpected array diagnostic %q", message)
		}
	})
	t.Run("comma and brace inside string", func(t *testing.T) {
		w := postRawJSON(handler, path, `{"name":"screen","content":"a,}"}`)
		var design struct{ Content string }
		if err := json.Unmarshal(w.Body.Bytes(), &design); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || design.Content != "a,}" {
			t.Fatalf("unexpected response %d: %s", w.Code, w.Body)
		}
	})
}

func TestCompareExactIntegers(t *testing.T) {
	db, _, _ := sandboxDB(t)
	handler := NewMux(db, unavailable{})
	for _, tc := range []struct {
		left, right, path, leftValue, rightValue string
		prefix                                   int
	}{
		{`[{"id":9007199254740992}]`, `[{"id":9007199254740993}]`, "input[0].id", "9007199254740992", "9007199254740993", 0},
		{`[{"a":0,"b":2},{"ids":[-184467440737095516160,1]}]`, `[{"b":2,"a":-0},{"ids":[-184467440737095516161,2]}]`, "input[1].ids[0]", "-184467440737095516160", "-184467440737095516161", 1},
		{`[]`, `[{"id":9007199254740993}]`, "input[0]", "null", `{"id":9007199254740993}`, 0},
		{`[{"value":true},{"items":[0,false]}]`, `[{"value":1},{"items":[false,-0.0]}]`, "", "", "", 2},
		{`[false,true]`, `[0,2]`, "input[1]", "true", "2", 1},
	} {
		body, _ := json.Marshal(map[string]string{"left_json": tc.left, "right_json": tc.right})
		w := postRawJSON(handler, "/openai-input-compare", string(body))
		var got struct {
			Prefix     int `json:"common_prefix_items"`
			Difference *struct {
				Path  string
				Left  json.RawMessage `json:"left_value"`
				Right json.RawMessage `json:"right_value"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Prefix != tc.prefix {
			t.Errorf("prefix for %s vs %s: %s (%v)", tc.left, tc.right, w.Body, err)
			continue
		}
		d := got.Difference
		if tc.path == "" {
			if d != nil {
				t.Errorf("expected equal inputs: %s", w.Body)
			}
		} else if d == nil || d.Path != tc.path || string(d.Left) != tc.leftValue || string(d.Right) != tc.rightValue {
			t.Errorf("compare %s: %s", tc.path, w.Body)
		}
	}
}

func TestObjectBodyContentType(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/api/design-systems", `{"name":"screen","content":"example"}`},
		{"/run_evals_stream", `{"models":["deepseek-flash"],"stack":"html_css","set_name":"demo","files":["screen.png"]}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			db, _, _ := sandboxDB(t)
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"<html>test</html>"}`)
			}))
			defer upstream.Close()
			db.Config.OpenAIKey, db.Config.OpenAIBaseURL, db.Config.Reports = "fixture", upstream.URL, true
			req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")
			w := httptest.NewRecorder()
			NewMux(db, unavailable{}).ServeHTTP(w, req)
			want := fmt.Sprintf(`{"detail":[{"type":"model_attributes_type","loc":["body"],"msg":"Input should be a valid dictionary or object to extract fields from","input":%q}]}`, tc.body)
			designs, err := db.Designs()
			if err != nil || len(designs) != 0 || db.HasIndex() || calls.Load() != 0 {
				t.Errorf("%s: designs=%v index=%v upstream calls=%d error=%v", tc.path, designs, db.HasIndex(), calls.Load(), err)
			}
			requireJSONResponse(t, w, 422, want)
		})
	}
	for _, ct := range []string{"", "application/json; charset=utf-8", "Application/Vnd.Example+Json"} {
		db, _, _ := sandboxDB(t)
		req := httptest.NewRequest("POST", "/api/design-systems", strings.NewReader(`{"name":"ok","content":"example"}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		NewMux(db, unavailable{}).ServeHTTP(w, req)
		if w.Code != 200 {
			t.Errorf("content type %q: %d %s", ct, w.Code, w.Body)
		}
	}
}

func TestEvalStartSessionName(t *testing.T) {
	for _, name := range []string{"", "Named session"} {
		db, _, _ := sandboxDB(t)
		h := NewMux(db, unavailable{})
		set := ""
		want := "null"
		if name != "" {
			w := postRawJSON(h, "/eval-sessions", `{"eval_set":"demo","name":"Named session"}`)
			if w.Code != 200 {
				t.Fatal(w.Body)
			}
			set = `,"set_name":"demo"`
			want = `"Named session"`
		}
		w := postRawJSON(h, "/run_evals_stream", `{"models":["deepseek-flash"],"stack":"html_css","files":["skip.txt"]`+set+"}")
		var event map[string]json.RawMessage
		if err := json.NewDecoder(w.Body).Decode(&event); err != nil || string(event["type"]) != `"start"` || string(event["eval_session_name"]) != want {
			t.Errorf("session %q: event=%s error=%v", name, event, err)
		}
	}
}

func TestEvalDiffMode(t *testing.T) {
	db, _, _ := sandboxDB(t)
	handler := NewMux(db, unavailable{})
	for _, path := range []string{"/run_evals", "/run_evals_stream"} {
		for _, tc := range []struct{ name, raw, kind, message string }{
			{"null", "null", "bool_type", "Input should be a valid boolean"},
			{"unrecognized string", `"maybe"`, "bool_parsing", "Input should be a valid boolean, unable to interpret input"},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				body := fmt.Sprintf(`{"models":[],"stack":"html_css","diff_mode":%s}`, tc.raw)
				want := fmt.Sprintf(`{"detail":[{"type":%q,"loc":["body","diff_mode"],"msg":%q,"input":%s}]}`, tc.kind, tc.message, tc.raw)
				requireJSONResponse(t, postRawJSON(handler, path, body), 422, want)
			})
		}
		for _, tc := range []struct{ name, field string }{
			{"omitted", ""}, {"false", `,"diff_mode":false`}, {"string false", `,"diff_mode":"false"`},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				// Selecting a non-PNG file yields zero model tasks in either endpoint.
				body := `{"models":["deepseek-flash"],"stack":"html_css","files":["notes.txt"]` + tc.field + "}"
				w := postRawJSON(handler, path, body)
				if path == "/run_evals" {
					requireJSONResponse(t, w, 200, "[]")
					return
				}
				if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-ndjson" {
					t.Fatalf("unexpected stream response %d: %s", w.Code, w.Body)
				}
				var event map[string]any
				if err := json.NewDecoder(w.Body).Decode(&event); err != nil {
					t.Fatal(err)
				}
				if event["type"] != "start" || event["diff_mode"] != false {
					t.Fatalf("unexpected start event: %v", event)
				}
			})
		}
	}
}

func TestExportAndCORS(t *testing.T) {
	db, _, png := sandboxDB(t)
	handler := CORS(NewMux(db, unavailable{}))
	const origin = "http://frontend.test"
	r := httptest.NewRequest("OPTIONS", "/api/export", nil)
	r.Header.Set("Origin", origin)
	r.Header.Set("Access-Control-Request-Method", "POST")
	r.Header.Set("Access-Control-Request-Headers", "Content-Type")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != origin || w.Header().Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Fatal(w.Result())
	}
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	b, _ := json.Marshal(map[string]string{"code": "<img src='" + data + "'><style>div{background:url(" + data + ")}</style><img src='blob:skip'>"})
	r = httptest.NewRequest(http.MethodPost, "/api/export", bytes.NewReader(b))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "screenshot-to-code-export.zip") {
		t.Fatal(w.Result())
	}
	z, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if e != nil {
		t.Fatal(e)
	}
	if len(z.File) != 2 {
		t.Fatal("archive members", len(z.File))
	}
	for _, f := range z.File {
		reader, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(reader)
		reader.Close()
		if e != nil {
			t.Fatal(e)
		}
		switch f.Name {
		case "index.html":
			if strings.Count(string(raw), "assets/image-1.png") != 2 || !strings.Contains(string(raw), "blob:skip") {
				t.Fatal(string(raw))
			}
		case "assets/image-1.png":
			if !bytes.Equal(raw, png) {
				t.Fatal("changed image")
			}
		default:
			t.Fatal(f.Name)
		}
	}
}

type available struct{ unavailable }

func (available) Available() bool { return true }
func TestPreviewCapability(t *testing.T) {
	db, _, _ := sandboxDB(t)
	w := httptest.NewRecorder()
	NewMux(db, available{}).ServeHTTP(w, httptest.NewRequest("GET", "/api/capabilities", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"screenshot_preview":true}` {
		t.Fatal(w.Body)
	}
}

func TestEvalStreamProgress(t *testing.T) {
	db, _, _ := sandboxDB(t)
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"<html>example</html>"}`+"\n\ndata: "+`{"type":"response.completed","response":{"usage":{"total_tokens":3}}}`+"\n\n")
	}))
	defer up.Close()
	db.Config.OpenAIKey = "replay"
	db.Config.OpenAIBaseURL = up.URL
	srv := httptest.NewServer(NewMux(db, unavailable{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+"/run_evals_stream", strings.NewReader(`{"models":["deepseek-flash"],"stack":"html_css"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatal(resp.Status)
	}
	scan := bufio.NewScanner(resp.Body)
	for _, kind := range []string{"start", "model_start", "task_complete", "complete"} {
		if !scan.Scan() {
			t.Fatal(kind, scan.Err())
		}
		var event map[string]any
		if err := json.Unmarshal(scan.Bytes(), &event); err != nil || event["type"] != kind {
			t.Fatal(kind, event, err)
		}
		if kind == "model_start" {
			close(release)
		}
	}
	if scan.Scan() || scan.Err() != nil {
		t.Fatal(scan.Text(), scan.Err())
	}
}

func TestEvalStreamKeepsEarlierModels(t *testing.T) {
	const valid, missing = "deepseek-flash", "fixture-unregistered-model"
	const html = "<html>complete fixture</html>"
	for _, tc := range []struct {
		name   string
		models []string
		events []string
		calls  int
	}{
		{"valid only", []string{valid}, []string{"start", "model_start", "task_complete", "complete"}, 1},
		{"invalid last", []string{valid, missing}, []string{"start", "model_start", "task_complete", "model_start", "error"}, 1},
		{"invalid first", []string{missing, valid}, []string{"start", "model_start", "error"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _, _ := sandboxDB(t)
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\ndata: {\"type\":\"response.completed\",\"response\":{}}\n\n", html)
			}))
			defer up.Close()
			db.Config.OpenAIBaseURL, db.Config.OpenAIKey, db.Config.Reports = up.URL, "fixture", true
			body, err := json.Marshal(map[string]any{"models": tc.models, "stack": "html_css", "files": []string{"screen.png"}})
			if err != nil {
				t.Fatal(err)
			}
			w := postRawJSON(NewMux(db, unavailable{}), "/run_evals_stream", string(body))
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-ndjson" {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body)
			}
			var kinds []string
			index := 0
			scan := bufio.NewScanner(w.Body)
			for scan.Scan() {
				var event map[string]any
				if err := json.Unmarshal(scan.Bytes(), &event); err != nil {
					t.Fatal(err)
				}
				kind, _ := event["type"].(string)
				kinds = append(kinds, kind)
				switch kind {
				case "start":
					if event["total_tasks"] != float64(len(tc.models)) {
						t.Fatal(event)
					}
				case "model_start":
					if index >= len(tc.models) || event["model"] != tc.models[index] || event["model_index"] != float64(index+1) {
						t.Fatal(event)
					}
					index++
				case "task_complete":
					if event["success"] != true || event["model"] != valid || event["output_file"] != "screen_0.html" {
						t.Fatal(event)
					}
				case "error":
					if event["message"] != "'"+missing+"' is not a valid Llm" {
						t.Fatal(event)
					}
				}
			}
			if scan.Err() != nil || !reflect.DeepEqual(kinds, tc.events) || int(calls.Load()) != tc.calls {
				t.Fatalf("events %v, upstream calls %d, scan error %v", kinds, calls.Load(), scan.Err())
			}
			results := filepath.Join(db.Config.EvalDir, "results")
			dirs, err := os.ReadDir(results)
			if err != nil || len(dirs) != 1+tc.calls { // sandboxDB seeds the "round" directory.
				t.Fatalf("result folders %v, error %v", dirs, err)
			}
			for _, dir := range dirs {
				if dir.Name() == "round" {
					continue
				}
				out, err := os.ReadFile(filepath.Join(results, dir.Name(), "screen_0.html"))
				if !strings.HasSuffix(dir.Name(), "_"+valid+"_html_css") || err != nil || string(out) != html {
					t.Fatalf("folder %q contains %q, error %v", dir.Name(), out, err)
				}
			}
			cfg := db.Config
			db.Close()
			reopened, err := storage.Open(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			rows, err := reopened.Query("SELECT model, status FROM runs")
			if err != nil || len(rows) != tc.calls {
				t.Fatalf("reopened runs %v, error %v", rows, err)
			}
			if tc.calls == 1 && (rows[0]["model"] != valid || rows[0]["status"] != "completed") {
				t.Fatal(rows[0])
			}
		})
	}
}

func TestEvalStreamCountsPastResultForRetiredModel(t *testing.T) {
	db, _, _ := sandboxDB(t)
	const model = "retired-model"
	// Seed both dates if the test crosses midnight while preparing the request.
	now := time.Now()
	for _, date := range []time.Time{now, now.AddDate(0, 0, 1)} {
		folder := filepath.Join(db.Config.EvalDir, "results", date.Format("Jan_02_2006")+"_"+model+"_html_css")
		if err := os.MkdirAll(folder, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "screen_0.html"), []byte("previous result"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	w := postRawJSON(NewMux(db, unavailable{}), "/run_evals_stream", `{"stack":"html_css","models":["retired-model"],"diff_mode":true}`)
	scan := bufio.NewScanner(w.Body)
	for _, want := range []string{"start", "model_start", "error"} {
		var event map[string]any
		if !scan.Scan() || json.Unmarshal(scan.Bytes(), &event) != nil || event["type"] != want {
			t.Fatalf("expected %s, got %s", want, scan.Text())
		}
		if want == "start" && (event["total_skipped_existing"] != float64(1) || event["total_tasks"] != float64(0)) {
			t.Fatal(event)
		}
	}
	if scan.Scan() || scan.Err() != nil {
		t.Fatalf("unexpected trailing event %s, error %v", scan.Text(), scan.Err())
	}
}

func TestExportLocalAndScriptAssets(t *testing.T) {
	_, _, png := sandboxDB(t)
	client := &http.Client{Transport: screenshotTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		if r.URL.Path == "/absent.png" {
			status = 404
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(bytes.NewReader(png))}, nil
	})}
	for _, tc := range []struct {
		code            string
		paths, contents []string
	}{
		{"<html><body>Hello</body></html>", []string{"index.html"}, []string{"<html><body>Hello</body></html>"}},
		{`<img src="/local-assets/screen.png"><script>const icon="https://replicate.delivery/icon.png";const missing="https://replicate.delivery/absent.png";</script>`, []string{"index.html", "assets/image-2.png"}, []string{`src="/local-assets/screen.png"`, `icon="assets/image-2.png"`, `missing="https://replicate.delivery/absent.png"`}},
	} {
		doc, err := parseExport(tc.code)
		if err != nil {
			t.Fatal(err)
		}
		data, err := doc.archive(t.Context(), client, "")
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if len(z.File) != len(tc.paths) {
			t.Fatal(z.File)
		}
		for i, f := range z.File {
			if f.Name != tc.paths[i] {
				t.Fatal(f.Name, tc.paths[i])
			}
			src, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(src)
			src.Close()
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				for _, want := range tc.contents {
					if !bytes.Contains(b, []byte(want)) {
						t.Fatalf("%s: %s", want, b)
					}
				}
			} else if !bytes.Equal(b, png) {
				t.Fatal("asset contents")
			}
		}
	}
}
