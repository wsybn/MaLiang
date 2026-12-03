package evals

import (
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/storage"
	"testing"
)

func TestHistoricalOutputFolders(t *testing.T) {
	root := t.TempDir()
	history := t.TempDir()
	other := t.TempDir()
	for _, dir := range []string{filepath.Join(root, "results", "first"), filepath.Join(root, "inputs")} {
		if e := os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
	}
	for _, p := range []string{filepath.Join(root, "results", "first", "screen_0.html"), filepath.Join(history, "screen_1.html"), filepath.Join(other, "outside.html")} {
		if e := os.WriteFile(p, []byte(p), 0644); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink(other, filepath.Join(history, "escape")); e != nil {
		t.Fatal(e)
	}
	db, e := storage.Open(config.Config{EvalDir: root, EvalExtraResultsDirs: []string{history}})
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := Suite{Generation: generation.Service{DB: db}}
	folders, e := s.Folders()
	if e != nil || len(folders) != 2 {
		t.Fatalf("folders %v, %v", folders, e)
	}
	results, e := s.Outputs([]string{filepath.Join(root, "results", "first"), history}, true)
	if e != nil || len(results) != 1 || len(results[0].Outputs) != 2 {
		t.Fatalf("historical comparison %v, %v", results, e)
	}
	for _, p := range []string{other, filepath.Join(history, "escape")} {
		if _, e := s.Outputs([]string{p}, true); e == nil {
			t.Fatal("read an unconfigured result directory")
		}
	}
}
