package storage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"screenshot-to-code/backend/internal/agent"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
)

func TestSnapshotSources(t *testing.T) {
	var otherCalls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherCalls.Add(1)
		http.Error(w, "outside image host", http.StatusForbidden)
	}))
	defer other.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved.png" {
			http.Redirect(w, r, other.URL+"/other.png", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer gateway.Close()
	root := t.TempDir()
	dir := filepath.Join(root, "images")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"outside.png", "images/ok.png"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "outside.png"), filepath.Join(dir, "link.png")); err != nil {
		t.Fatal(err)
	}
	s, err := storage.NewSnapshots(assets.NewStore(dir, "http://localhost:7001"), gateway.URL)
	if err != nil {
		t.Fatal(err)
	}
	sources := []string{"/local-assets/ok.png", "/local-assets/link.png", gateway.URL + "/good.png", gateway.URL + "/moved.png", other.URL + "/other.png"}
	var page strings.Builder
	for _, ref := range sources {
		page.WriteString("<img src=\"" + ref + "\">")
	}
	output := t.TempDir()
	if err := s.Save(context.Background(), output, page.String(), "", nil); err != nil {
		t.Fatal(err)
	}
	var manifest []map[string]any
	raw, err := os.ReadFile(filepath.Join(output, "assets_manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	statuses := map[string]any{}
	for _, m := range manifest {
		statuses[m["url"].(string)] = m["status"]
	}
	for i, want := range []string{"copied", "missing", "downloaded", "failed", "failed"} {
		if got := statuses[sources[i]]; got != want {
			t.Errorf("item %d status %v, want %s", i, got, want)
		}
	}
	if otherCalls.Load() != 0 {
		t.Error("untrusted server received a request")
	}
}

func TestHistorySnapshotUsesRunAssetOrigin(t *testing.T) {
	dir := t.TempDir()
	original := []byte("local image bytes")
	if err := os.WriteFile(filepath.Join(dir, "shared.png"), original, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(config.Config{Assets: dir, AssetBaseURL: "http://localhost:7001", LogsDir: t.TempDir(), Reports: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// Both requests share a snapshot writer and reference the same filename.
	// Their proxy addresses are local test addresses outside the legacy aliases.
	hosts := []string{"127.0.0.2", "127.0.0.3"}
	for i, host := range hosts {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			origin := "http://" + host
			own := origin + ":80/local-assets/shared.png"
			other := "http://" + hosts[1-i] + "/local-assets/shared.png"
			https := "https://" + host + "/local-assets/shared.png"
			otherPort := origin + ":8080/local-assets/shared.png"
			foreignImages := `<img src="` + other + `"><img src="` + https + `"><img src="` + otherPort + `">`
			page := `<img src="` + own + `"><img src="/local-assets/shared.png">` + foreignImages
			rec := db.Start(storage.RunInfo{Generation: "generation", Entry: "websocket", AssetBaseURL: origin}, model.Spec{}, nil)
			rec.End(t.Context(), page, nil)
			runDir := filepath.Join(db.RunsDir, rec.ID)
			html, err := os.ReadFile(filepath.Join(runDir, "final_selfcontained.html"))
			want := `<img src="assets/shared.png"><img src="assets/shared.png">` + foreignImages
			if err != nil || string(html) != want {
				t.Fatalf("history HTML %q, error %v", html, err)
			}
			image, err := os.ReadFile(filepath.Join(runDir, "assets", "shared.png"))
			if err != nil || string(image) != string(original) {
				t.Fatalf("snapshot image %q, error %v", image, err)
			}
		})
	}
}

func TestHistorySnapshotUsesCandidatesSavedAssets(t *testing.T) {
	original, err := os.ReadFile("../../testdata/parity/reference.png")
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(config.Config{Assets: t.TempDir(), LogsDir: t.TempDir(), Reports: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	a := assets.NewStore(db.Config.Assets, "http://127.0.0.2:8080")
	a.Temporary = t.TempDir()
	b := a
	b.BaseURL = "http://127.0.0.2:8081"
	input := assets.DataURL(original, "image/png")
	idA, err := a.Stage(input)
	if err != nil || idA == "" {
		t.Fatalf("stage A: ID %q, error %v", idA, err)
	}
	idB, err := b.Stage(input)
	if err != nil || idB != idA {
		t.Fatalf("stage B: ID %q, want %q, error %v", idB, idA, err)
	}
	// This file exists in permanent storage, but has no staging metadata.
	// Asking the tool for both IDs must produce a mixed success/error batch.
	failed, err := b.Save([]byte("another file"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	start := func(store assets.Store) *storage.Recorder {
		return db.Start(storage.RunInfo{Entry: "websocket", AssetBaseURL: store.BaseURL}, model.Spec{}, nil)
	}
	runA, runB, withoutSave := start(a), start(b), start(a)
	save := func(rec *storage.Recorder, store assets.Store) string {
		t.Helper()
		call := providers.Call{ID: "save", Name: "save_assets", Arguments: providers.Object{"asset_ids": []any{idA, failed.ID}}}
		rec.ToolStart(call.ID, call)
		toolbox := agent.Toolbox{Store: store}
		result := toolbox.Execute(t.Context(), call)
		rec.ToolEnd(t.Context(), call.ID, call, result)
		rows, ok := result.Data["images"].([]providers.Object)
		if !result.OK || !ok || len(rows) != 2 || rows[0]["status"] != "ok" || rows[1]["status"] != "error" || rows[1]["public_url"] != nil {
			t.Fatalf("unexpected save_assets result: %+v", result)
		}
		raw, _ := rows[0]["public_url"].(string)
		if !strings.HasPrefix(raw, b.BaseURL+"/local-assets/") {
			t.Fatalf("expected the shared staging metadata to yield B's URL, got %q", raw)
		}
		return raw
	}
	raw := save(runA, a)
	if got := save(runB, b); got != raw {
		t.Fatalf("B saved %q, A saved %q", got, raw)
	}
	name := filepath.Base(raw)
	archived := "assets/" + name
	relative := "/local-assets/" + name
	img := func(ref string) string { return `<img src="` + ref + `">` }
	// Check lookalikes on both sides of the issued URL in the document.
	query, fragment := raw+"?v=1", raw+"#v1"
	longer := raw + "(preview).png"
	foreign := "http://127.0.0.3:8081" + relative
	css := func(ref string) string { return "<style>body{background:url(" + ref + ")}</style>" }
	unissued := img(failed.URL) + img(foreign) + img(longer)
	thumbnail := img("/thumbnail?src=" + raw)
	pageA := thumbnail + img(query) + img(raw) + img(fragment) + img(relative) + css(raw) + unissued
	wantA := thumbnail + img(query) + img(archived) + img(fragment) + img(archived) + css(archived) + unissued
	for _, tc := range []struct {
		label      string
		rec        *storage.Recorder
		page, want string
		manifest   map[string]string
	}{
		{"A", runA, pageA, wantA, map[string]string{
			raw: "local/copied", relative: "local/deduped",
			query: "remote/failed", fragment: "remote/failed", longer: "remote/failed",
			failed.URL: "remote/failed", foreign: "remote/failed",
		}},
		{"B", runB, img(raw) + thumbnail, img(archived) + thumbnail, map[string]string{raw: "local/copied"}},
		{"A without tool result", withoutSave, img(raw), img(raw), map[string]string{raw: "remote/failed"}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			tc.rec.End(t.Context(), tc.page, nil)
			dir := filepath.Join(db.RunsDir, tc.rec.ID)
			for file, want := range map[string]string{"final.html": tc.page, "final_selfcontained.html": tc.want} {
				got, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q, want %q, error %v", file, got, want, err)
				}
			}
			data, err := os.ReadFile(filepath.Join(dir, "assets_manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			var rows []struct{ URL, Kind, Status, File string }
			if err := json.Unmarshal(data, &rows); err != nil {
				t.Fatal(err)
			}
			gotStatuses := make(map[string]string)
			for _, row := range rows {
				gotStatuses[row.URL] = row.Kind + "/" + row.Status
				if row.Kind == "local" {
					copied, err := os.ReadFile(filepath.Join(dir, row.File))
					if row.File != archived || err != nil || !bytes.Equal(copied, original) {
						t.Fatalf("incorrect archived image for %s: %q, error %v", row.URL, row.File, err)
					}
				}
			}
			if len(rows) != len(tc.manifest) || !maps.Equal(gotStatuses, tc.manifest) {
				t.Fatalf("manifest = %v, want %v", rows, tc.manifest)
			}
		})
	}
}
