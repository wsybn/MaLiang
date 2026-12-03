package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"strings"
	"sync/atomic"
	"testing"
)

type imageReplay func(*http.Request) (*http.Response, error)

func (f imageReplay) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRecorderToolAssets(t *testing.T) {
	db, e := Open(config.Config{Assets: t.TempDir(), LogsDir: t.TempDir(), Reports: true})
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var calls atomic.Int32
	db.Snapshots.remote = &http.Client{Transport: imageReplay(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("fixture")), Header: http.Header{"Content-Type": {"image/png"}}}, nil
	})}
	spec := model.Spec{Name: "fixture", APIName: "fixture", Provider: "openai"}
	call := providers.Call{Name: "generate_images", ID: "upstream"}
	url := "https://replicate.delivery/test/asset.png"
	res := providers.Result{OK: true, Data: Object{"images": Object{"icon": url}}}
	rec := db.Start(RunInfo{Entry: "websocket", Generation: "fixture"}, spec, nil)
	rec.ToolStart("a", call)
	rec.ToolEnd(context.Background(), "a", call, res)
	rec.ToolStart("b", call)
	rec.ToolEnd(context.Background(), "b", call, res)
	rec.End(context.Background(), "", nil)
	b, e := os.ReadFile(filepath.Join(rec.dir, "run.json"))
	if e != nil {
		t.Fatal(e)
	}
	var manifest struct {
		Files []struct{ Status, File string } `json:"tool_assets"`
	}
	if e = json.Unmarshal(b, &manifest); e != nil || len(manifest.Files) != 1 || manifest.Files[0].Status != "saved" {
		t.Fatal(string(b), e)
	}
	if _, e = os.Stat(filepath.Join(rec.dir, manifest.Files[0].File)); e != nil {
		t.Fatal(e)
	}
	db.Config.Reports = false
	off := db.Start(RunInfo{}, spec, nil)
	off.ToolEnd(context.Background(), "c", call, res)
	off.End(context.Background(), "", errors.New("ignored"))
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}
