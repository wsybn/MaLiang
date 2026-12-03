package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/assets"
	"strings"
	"testing"
)

type replay func(*http.Request) (*http.Response, error)

func (f replay) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestImageEvaluationFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "prompts.json")
	if e := os.WriteFile(path, []byte(`["one",{"id":"x","category":"Hero art","prompt":"two"}]`), 0644); e != nil {
		t.Fatal(e)
	}
	prompts, e := load(path)
	if e != nil || len(prompts) != 2 || prompts[0].ID != "001" {
		t.Fatal(prompts, e)
	}
	client := &http.Client{Transport: replay(func(r *http.Request) (*http.Response, error) {
		raw, ct := `{"id":"fixture"}`, "application/json"
		switch {
		case r.URL.Host == "img.example":
			raw = "image bytes"
			ct = "image/png"
		case r.Method == "GET":
			raw = `{"status":"succeeded","output":"https://img.example/sample.png"}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(raw)), Request: r}, nil
	})}
	for _, name := range []string{"flux_2_klein", "z_image_turbo"} {
		if e = runModel(context.Background(), name, dir, prompts, assets.Replicate{Key: "test", Client: client}, client); e != nil {
			t.Fatal(e)
		}
		matches, e := filepath.Glob(filepath.Join(dir, "*_"+name, "manifest.json"))
		if e != nil || len(matches) != 1 {
			t.Fatal(matches, e)
		}
		raw, e := os.ReadFile(matches[0])
		if e != nil {
			t.Fatal(e)
		}
		var m struct {
			Success int `json:"success_count"`
			Results []result
		}
		if e = json.Unmarshal(raw, &m); e != nil || m.Success != 2 || m.Results[1].File != "x_hero-art.png" {
			t.Fatal(string(raw), e)
		}
		for _, n := range []string{"timings.tsv", m.Results[0].File, m.Results[1].File} {
			if _, e := os.Stat(filepath.Join(filepath.Dir(matches[0]), n)); e != nil {
				t.Fatal(e)
			}
		}
	}
}
