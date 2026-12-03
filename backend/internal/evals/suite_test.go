package evals

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEvalSetSessionAndRunner(t *testing.T) {
	root := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(root, p)
		if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(s), 0644); e != nil {
			t.Fatal(e)
		}
	}
	put("sets/text/briefs.json", `{"briefs":[{"id":"task-1","brief":"green card","title":"Card"}]}`)
	put("sets/image/inputs/a.png", "sample")
	var requests atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"<html>result</html>"}`+"\n\ndata: "+`{"type":"response.completed","response":{"usage":{"total_tokens":3}}}`+"\n\n")
	}))
	defer up.Close()
	cfg := config.Config{Assets: filepath.Join(root, "assets"), LogsDir: filepath.Join(root, "logs"), EvalDir: root, Reports: true, OpenAIKey: "fixture", OpenAIBaseURL: up.URL}
	db, e := storage.Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := Suite{Generation: generation.Service{DB: db}}
	sets, e := s.ListSets()
	if e != nil || len(sets) != 2 {
		t.Fatal(sets, e)
	}
	imgs, e := s.GetSet("image")
	if e != nil || len(imgs.Images) != 1 || len(imgs.Images[0].SHA) != 64 {
		t.Fatal(imgs, e)
	}
	if _, e := s.Image("image", "../outside.png"); e == nil {
		t.Fatal("unscoped image")
	}
	put("sets/image/inputs/a.png", "new sample")
	updated, e := s.GetSet("image")
	if e != nil || updated.Images[0].SHA == imgs.Images[0].SHA {
		t.Fatal(updated, e)
	}
	a, e := s.CreateSession("image", "Image", false)
	if e != nil {
		t.Fatal(e)
	}
	imageMatrix, e := s.Matrix(a.ID)
	if e != nil || !reflect.DeepEqual(imageMatrix["default_models"], generation.CreateDefaults("image")) {
		t.Fatal(imageMatrix, e)
	}
	b, e := s.CreateSession("text", "Briefs", false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateSession("image", "", true); e == nil {
		t.Fatal("mixed active sets")
	}
	if _, e = s.Activate(a.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Activate(b.ID); e != nil {
		t.Fatal(e)
	}
	name := "deepseek-flash"
	req := Request{Set: "text", Models: []string{name}, Stack: "html_css", Diff: true}
	batch, e := s.Prepare(req)
	if e != nil || batch.Session.ID != b.ID || len(batch.Groups[0].Items) != 1 {
		t.Fatal(batch, e)
	}
	var events []string
	outs, e := s.Run(context.Background(), batch, func(v Object) { events = append(events, v["type"].(string)) })
	if e != nil || requests.Load() != 1 || !reflect.DeepEqual(events, []string{"start", "model_start", "task_complete", "complete"}) || len(outs) != 1 {
		t.Fatal(outs, events, e)
	}
	out, e := os.ReadFile(filepath.Join(batch.Groups[0].OutputDir, outs[0]))
	if e != nil || string(out) != "<html>result</html>" {
		t.Fatal(string(out), e)
	}
	again, e := s.Prepare(req)
	if e != nil || again.Groups[0].Skipped != 1 || len(again.Groups[0].Items) != 0 {
		t.Fatal(again, e)
	}
	if e = s.ModelPrefs(b.ID, []string{name}, "", "", true); e != nil {
		t.Fatal(e)
	}
	if e = s.ModelPrefs(b.ID, nil, name, "keep", false); e != nil {
		t.Fatal(e)
	}
	matrix, e := s.Matrix(b.ID)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(matrix)
	for _, part := range []string{"task-1", "green card", `"source":"eval"`, `"deepseek-flash":"keep"`} {
		if !strings.Contains(string(raw), part) {
			t.Fatal(string(raw))
		}
	}
	if e = os.Rename(filepath.Join(root, "sets/text"), filepath.Join(root, "removed")); e != nil {
		t.Fatal(e)
	}
	matrix, e = s.Matrix(b.ID)
	if e != nil || matrix["set_missing"] != true {
		t.Fatal(e, matrix)
	}
	if _, e = s.GetSet("../text"); e == nil {
		t.Fatal("invalid set name")
	}
	put("sets/bad/briefs.json", `{"briefs":[{"id":"../invalid","brief":"sample"}]}`)
	if _, err := s.GetSet("bad"); err == nil {
		t.Fatal("invalid brief id")
	}
	manifest := filepath.Join(root, "sets/image/manifest.json")
	bts, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bts), updated.Images[0].SHA) {
		t.Fatal("hash missing from manifest")
	}
	put("sets/image/manifest.json", strings.Replace(string(bts), updated.Images[0].SHA, "cached-value", 1))
	cached, err := s.GetSet("image")
	if err != nil || cached.Images[0].SHA != "cached-value" {
		t.Fatal(cached, err)
	}
	if e = os.Remove(filepath.Join(root, "sets/image/inputs/a.png")); e != nil {
		t.Fatal(e)
	}
	empty, err := s.GetSet("image")
	if err != nil || len(empty.Images) != 0 {
		t.Fatal(empty, err)
	}
	bts, err = os.ReadFile(manifest)
	if err != nil || strings.Contains(string(bts), "a.png") {
		t.Fatal(string(bts), err)
	}
}

// The virtual column fails if SQLite materializes the model of an unrelated run.
func TestMatrixReadsOnlyMatchingImageRuns(t *testing.T) {
	root := t.TempDir()
	inputs := filepath.Join(root, "sets", "image", "inputs")
	if err := os.MkdirAll(inputs, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inputs, "a.png"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(config.Config{EvalDir: root, LogsDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Suite{Generation: generation.Service{DB: db}}
	session, err := s.CreateSession("image", "Early", false)
	if err != nil {
		t.Fatal(err)
	}
	set, err := s.GetSet("image")
	if err != nil {
		t.Fatal(err)
	}
	for _, hash := range []string{set.Images[0].SHA, "unrelated"} {
		err := db.Exec(`INSERT INTO runs(run_id,generation_id,variant_index,entry_point,model,created_at,run_dir,input_image_sha256)
			VALUES (?,'g',0,'websocket','fixture',?,'/',?)`, hash, session.Created, hash)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`ALTER TABLE runs RENAME COLUMN model TO fixture_model;
		ALTER TABLE runs ADD COLUMN model TEXT GENERATED ALWAYS AS (
			CASE WHEN input_image_sha256='unrelated' THEN json_extract('invalid JSON','$') ELSE fixture_model END
		) VIRTUAL`); err != nil {
		t.Fatal(err)
	}
	matrix, err := s.Matrix(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(matrix["cells"])
	if err != nil || !strings.Contains(string(data), set.Images[0].SHA) || strings.Contains(string(data), "unrelated") {
		t.Fatalf("cells=%s err=%v", data, err)
	}
}

func TestBenchmarkFixture(t *testing.T) {
	targets, e := benchmarkTargets()
	if e != nil {
		t.Fatal(e)
	}
	categories := map[string]int{}
	for _, v := range targets {
		categories[v.Category]++
		if v.Category == "multiple_source_images" && (v.Image == nil || *v.Image != 2) {
			t.Fatal(v)
		}
		if v.Category == "absent_target" && (v.Image != nil || v.Box != nil) {
			t.Fatal(v)
		}
	}
	if len(categories) != 6 || categories["duplicate_instance"] != 2 {
		t.Fatal(categories)
	}
	for i, size := range [][2]int{{1200, 800}, {1000, 700}} {
		f, e := benchmarkData.Open(fmt.Sprintf("benchmarkdata/fixture_source_%d.png", i+1))
		if e != nil {
			t.Fatal(e)
		}
		c, e := png.DecodeConfig(f)
		f.Close()
		if e != nil || c.Width != size[0] || c.Height != size[1] {
			t.Fatal(c, e)
		}
	}
	base := []float64{0, 0, 500, 500}
	if intersectionOverUnion(base, base) != 1 || intersectionOverUnion(base, []float64{500, 500, 1000, 1000}) != 0 || math.Abs(intersectionOverUnion(base, []float64{250, 250, 750, 750})-1./7) > 1e-9 {
		t.Fatal("IoU")
	}
}
func TestComparisonAndAssetRewriting(t *testing.T) {
	for _, c := range []struct {
		l, r   string
		prefix int
		path   string
	}{{`{"input":[{"role":"system","content":"A"}]}`, `[{"role":"system","content":"A"}]`, 1, ""}, {`[{},{"content":[{"text":"A"}]}]`, `[{},{"content":[{"text":"B"}]}]`, 1, "input[1].content[0].text"}, {`[]`, `[{}]`, 0, "input[0]"}} {
		got, e := Compare(c.l, c.r)
		if e != nil || got["common_prefix_items"] != c.prefix {
			t.Fatal(got, e)
		}
		if c.path != "" && got["difference"].(Object)["path"] != c.path {
			t.Fatal(got)
		}
	}
	if _, e := Compare("{", "[]"); e == nil {
		t.Fatal("invalid JSON")
	}
	html := normalizeAssets(`<img src="/local-assets/a.png"><img src="https://cdn.test/b.png">`, "http://backend:7001")
	if !strings.Contains(html, "http://backend:7001/local-assets/a.png") || !strings.Contains(html, "https://cdn.test/b.png") {
		t.Fatal(html)
	}
}
