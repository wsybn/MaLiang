package evals

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/assets"
	"strings"
	"testing"
)

func TestBenchmarkReportReplay(t *testing.T) {
	targets, e := benchmarkTargets()
	if e != nil {
		t.Fatal(e)
	}
	byDescription := map[string]target{}
	for _, v := range targets {
		byDescription[v.Description] = v
	}
	detect := func(_ context.Context, s []assets.SourceImage, queries []assets.AssetQuery) ([]assets.Detection, assets.BatchMetrics, error) {
		if len(s) != 2 {
			t.Fatal(len(s))
		}
		var out []assets.Detection
		for _, q := range queries {
			v := byDescription[q.Description]
			out = append(out, assets.Detection{ID: q.ID, Image: v.Image, Box: v.Box})
		}
		return out, assets.BatchMetrics{Total: 100}, nil
	}
	dir := t.TempDir()
	if e := benchmark(context.Background(), dir, .5, detect, detect); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil {
		t.Fatal(e)
	}
	var m struct {
		Profiles []struct {
			Name    string
			Success int `json:"success_count"`
			Count   int `json:"request_count"`
		}
	}
	if e = json.Unmarshal(raw, &m); e != nil || len(m.Profiles) != 3 {
		t.Fatal(e)
	}
	html, e := os.ReadFile(filepath.Join(dir, "report.html"))
	if e != nil {
		t.Fatal(e)
	}
	for i, p := range m.Profiles {
		calls := 1
		if i == 0 {
			calls = len(targets)
		}
		if p.Success != len(targets) || p.Count != calls || !strings.Contains(string(html), p.Name) {
			t.Fatal(p)
		}
	}
}
