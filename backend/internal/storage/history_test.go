package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"strings"
	"testing"
	"time"
)

func TestLegacyIndexAndRecorder(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{Reports: true, Assets: filepath.Join(root, "assets"), LogsDir: root, DesignFile: filepath.Join(root, "designs.json")}
	dir := filepath.Join(root, "agent_runs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	b, e := os.ReadFile("../../testdata/parity/historical-index.sql")
	if e != nil {
		t.Fatal(e)
	}
	legacy, e := sql.Open("sqlite", filepath.Join(dir, "index.db"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = legacy.Exec(string(b)); e != nil {
		t.Fatal(e)
	}
	legacy.Close()
	db, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	old, e := db.Run("run_20260101_120000_aabbccdd")
	if e != nil || old["generation_id"] != "gen_fixture" || old["eval_set"] != nil {
		t.Fatal(old, e)
	}
	ctx := context.Background()
	spec, _ := model.Lookup("gpt-5.5 (high thinking)")
	rec := db.Start(RunInfo{Generation: "gen_fixture", Entry: "eval", Variant: 1, Session: "sample", Set: "set", Input: "screen.png"}, spec, []model.Message{model.UserMedia("msg", []string{"data:image/png;base64,YQ=="})})
	call := providers.Call{ID: "id", Name: "create_file", Arguments: Object{"content": "<html>generated</html>"}}
	rec.Request(Object{"demo": []byte{0xfb, 0xff}})
	rec.Delta(providers.Delta{Type: "thinking_delta", Text: "plan"}, "event")
	rec.Response(providers.Turn{Usage: &costs.Usage{Input: 100, Output: 10, CacheRead: 20, Total: 130}, Calls: []providers.Call{call}})
	rec.ToolStart("id", call)
	rec.ToolEnd(ctx, "id", call, providers.Result{OK: true, Data: Object{"content": "ok"}})
	rec.SetCode(5, "test")
	rec.Request(Object{"second": true})
	rec.Response(providers.Turn{Text: "done", Usage: &costs.Usage{Input: 1, Total: 1}})
	rec.End(ctx, "<html>generated</html>", nil)
	rec.End(ctx, "", errors.New("duplicate"))
	row, e := db.Run(rec.ID)
	if e != nil || row["status"] != "completed" || row["eval_session"] != "sample" || row["input_tokens"] != int64(101) || row["num_llm_calls"] != int64(2) || row["num_tool_calls"] != int64(1) || row["total_cost_usd"] == nil || row["input_image_sha256"] == nil {
		t.Fatal(row, e)
	}
	detail, e := db.Detail(rec.ID, false)
	if e != nil {
		t.Fatal(e)
	}
	all, e := db.Detail(rec.ID, true)
	if e != nil || len(all["events"].([]Object)) != len(detail["events"].([]Object))+1 {
		t.Fatal(e, all)
	}
	reports, e := db.Reports()
	if e != nil {
		t.Fatal(e)
	}
	entries := reports["reports"].([]Object)
	if len(entries) != 2 {
		t.Fatal(entries)
	}
	data, e := db.Report(entries[0]["filename"].(string))
	if e != nil || data == nil {
		t.Fatal(e)
	}
	if _, e = db.Report("../unknown"); e == nil {
		t.Fatal("unknown report")
	}
	f, e := db.Output(rec.ID, "")
	if e != nil {
		t.Fatal(e)
	}
	raw, e := io.ReadAll(f)
	f.Close()
	if e != nil || !strings.Contains(string(raw), "generated") {
		t.Fatal(e)
	}
	for _, p := range entries {
		file := filepath.Join(db.ReportsDir, p["filename"].(string))
		when := time.Now().AddDate(0, 0, -10)
		if e = os.Chtimes(file, when, when); e != nil {
			t.Fatal(e)
		}
	}
	deleted, e := db.Prune(7, false)
	if e != nil || deleted["deleted_count"] != 2 {
		t.Fatal(deleted, e)
	}
	if _, e = db.Run(rec.ID); e != nil {
		t.Fatal(e)
	}
	db.Close()
	reopened, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	if _, e = reopened.Run(rec.ID); e != nil {
		t.Fatal(e)
	}
	when := time.Now().AddDate(0, 0, -14)
	if e = os.Chtimes(filepath.Join(dir, rec.ID), when, when); e != nil {
		t.Fatal(e)
	}
	if _, e = reopened.Prune(7, true); e != nil {
		t.Fatal(e)
	}
	if _, e = reopened.Run(rec.ID); e == nil {
		t.Fatal("stale index row")
	}
}
func TestOptionalRecorderAndFailure(t *testing.T) {
	cfg := config.Config{LogsDir: t.TempDir(), Assets: t.TempDir()}
	db, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	r := db.Start(RunInfo{}, model.Spec{}, nil)
	if r != nil || db.HasIndex() {
		t.Fatal("logging was disabled")
	}
	r.End(context.Background(), "", nil)
	db.Config.Reports = true
	r = db.Start(RunInfo{Generation: "g", Entry: "test"}, model.Spec{Name: "unknown", Provider: "gemini", APIName: "unpriced"}, nil)
	r.Request(Object{"parts": []byte{0xfb, 0xff}})
	r.Response(providers.Turn{})
	r.End(context.Background(), "", errors.New("upstream failed"))
	row, e := db.Run(r.ID)
	if e != nil || row["has_unpriced_calls"] != true || row["total_cost_usd"] != nil || row["error"] != "upstream failed" {
		t.Fatal(row, e)
	}
	b, e := os.ReadFile(r.reportPath)
	if e != nil || !strings.Contains(string(b), "+/8=") {
		t.Fatal(string(b), e)
	}
}

func TestRecorderRequestFailure(t *testing.T) {
	db, err := Open(config.Config{LogsDir: t.TempDir(), Assets: t.TempDir(), Reports: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, _ := model.Lookup("gpt-5.5 (high thinking)")
	r := db.Start(RunInfo{Entry: "websocket", Generation: "fixture"}, m, nil)
	r.Request(Object{"turn": 1})
	path := r.reportPath
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r.Request(Object{"unsupported": make(chan string)})
	r.Response(providers.Turn{Usage: &costs.Usage{Input: 2}})
	r.End(t.Context(), "<html>ok</html>", nil)
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("previous report changed", err)
	}
	row, err := db.Run(r.ID)
	if err != nil || row["status"] != "completed" {
		t.Fatal(row, err)
	}
}
func TestPersistentDesignSystems(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "design.json")
	cfg := config.Config{Assets: dir, DesignFile: p}
	old := Design{"legacy", "old", "content", "2020-01-01", "2020-01-01"}
	b, _ := json.Marshal([]Design{old})
	if e := os.WriteFile(p, b, 0644); e != nil {
		t.Fatal(e)
	}
	db, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	name, content := " New ", "styles"
	created, e := db.ChangeDesign("", &name, &content, false)
	if e != nil || created.Name != "New" || created.ID == "" {
		t.Fatal(created, e)
	}
	db.Close()
	db, e = Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	list, e := db.Designs()
	if e != nil || len(list) != 2 || list[0] != old {
		t.Fatal(list, e)
	}
	name = "Changed"
	changed, e := db.ChangeDesign(created.ID, &name, nil, false)
	if e != nil || changed.Content != content {
		t.Fatal(changed, e)
	}
	if _, e = db.ChangeDesign(created.ID, nil, nil, true); e != nil {
		t.Fatal(e)
	}
	remaining, e := db.Designs()
	if e != nil || len(remaining) != 1 || remaining[0] != old {
		t.Fatal(remaining, e)
	}
}
