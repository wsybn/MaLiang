package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"testing"
)

type scripted struct {
	turns   []providers.Turn
	results []providers.Executed
	start   func(func(providers.Delta))
	err     error
}

func (s *scripted) Stream(ctx context.Context, send func(providers.Delta)) (providers.Turn, error) {
	if s.start != nil {
		s.start(send)
		s.start = nil
	}
	if len(s.turns) == 0 {
		return providers.Turn{}, s.err
	}
	v := s.turns[0]
	s.turns = s.turns[1:]
	return v, s.err
}
func (s *scripted) Append(ctx context.Context, t providers.Turn, results []providers.Executed) error {
	s.results = append(s.results, results...)
	return nil
}
func TestAgentBudgetAndEvents(t *testing.T) {
	for _, tc := range []struct {
		name, api string
		input     int64
		tool      bool
		want      error
	}{
		{"at budget", "gpt-5.5", 600000, true, nil}, {"above budget", "gpt-5.5", 600001, true, ErrBudget}, {"finished above budget", "gpt-5.5", 600001, false, nil}, {"unknown price", "unknown", 99999999, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := "<html>test</html>"
			call := providers.Call{ID: "call-a", Name: "create_file", Arguments: Object{"content": page}}
			turn := providers.Turn{Text: page, Usage: &costs.Usage{Input: tc.input}}
			if tc.tool {
				turn.Calls = []providers.Call{call}
			}
			s := scripted{turns: []providers.Turn{turn, {}}}
			seen := map[string][]Event{}
			e := Engine{Tools: &Toolbox{}, Model: model.Spec{APIName: tc.api}, Send: func(v Event) { seen[v.Type] = append(seen[v.Type], v) }}
			s.start = func(send func(providers.Delta)) { send(providers.Delta{Type: "assistant_delta", Text: "preparing"}) }
			got, err := e.Run(context.Background(), &s)
			if !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
			if err == nil && got != page {
				t.Fatal(got)
			}
			if tc.tool && err == nil {
				if len(s.results) != 1 || !s.results[0].Result.OK || seen["toolStart"][0].ID != "call-a" || seen["toolResult"][0].ID != "call-a" {
					t.Fatal(seen)
				}
			}
		})
	}
	e := Engine{Tools: &Toolbox{}}
	if _, err := e.Run(context.Background(), &scripted{}); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
	boom := errors.New("upstream closed")
	if _, err := e.Run(context.Background(), &scripted{err: boom}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestAgentBudgetAcrossTurns(t *testing.T) {
	tool := providers.Call{ID: "tool", Name: "create_file", Arguments: Object{"content": "<html>done</html>"}}
	for _, extra := range []int64{0, 1} {
		session := &scripted{}
		for i := 0; i < 15; i++ {
			input := int64(40000)
			if i == 14 {
				input += extra
			}
			session.turns = append(session.turns, providers.Turn{Calls: []providers.Call{tool}, Usage: &costs.Usage{Input: input}})
		}
		session.turns = append(session.turns, providers.Turn{})
		engine := Engine{Tools: &Toolbox{}, Model: model.Spec{APIName: "gpt-5.5"}}
		html, err := engine.Run(t.Context(), session)
		if extra == 0 && (err != nil || html != "<html>done</html>" || len(session.results) != 15) {
			t.Errorf("exact budget: %d tools, html=%q, err=%v", len(session.results), html, err)
		}
		if extra > 0 && !errors.Is(err, ErrBudget) {
			t.Errorf("over budget: %v", err)
		}
	}
}

func TestAgentRecordsCompletionAndFailure(t *testing.T) {
	db, err := storage.Open(config.Config{Assets: t.TempDir(), LogsDir: t.TempDir(), Reports: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, _ := model.Lookup("gpt-5.5 (high thinking)")
	for _, fail := range []bool{false, true} {
		rec := db.Start(storage.RunInfo{Generation: "gen-fixture", Entry: "websocket"}, m, nil)
		session := &scripted{turns: []providers.Turn{{Text: "<html>ok</html>", Usage: &costs.Usage{Input: 10, Output: 3, Total: 13}}}}
		session.start = func(send func(providers.Delta)) { rec.Request(Object{"sample": true}) }
		status := "completed"
		if fail {
			session.err = errors.New("upstream error")
			status = "failed"
		}
		engine := Engine{Tools: &Toolbox{}, Model: m, Recorder: rec}
		_, err := engine.Run(t.Context(), session)
		if (err != nil) != fail {
			t.Fatal(err)
		}
		row, err := db.Run(rec.ID)
		if err != nil || row["status"] != status || (!fail && row["total_tokens"] != int64(13)) {
			t.Fatal(row, err)
		}
	}
}
func TestToolDefinitionsAndSummaries(t *testing.T) {
	read := func(name string, v any) {
		b, e := os.ReadFile("../../testdata/parity/" + name + ".json")
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, v); e != nil {
			t.Fatal(e)
		}
	}
	var table [][]string
	read("tool-availability", &table)
	for mask, want := range table {
		names := []string{}
		for _, tool := range model.Tools(mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0) {
			names = append(names, tool.Name)
			if tool.Parameters == nil || tool.StrictParameters == nil || tool.Description == "" {
				t.Fatal(tool.Name)
			}
		}
		if !reflect.DeepEqual(want, names) {
			t.Fatal(mask, names)
		}
	}
	var cases []struct {
		Name               string
		Arguments, Summary Object
	}
	read("tool-summaries", &cases)
	box := Toolbox{File: File{Path: "index.html"}}
	for _, c := range cases {
		b, _ := json.Marshal(box.summary(providers.Call{Name: c.Name, Arguments: c.Arguments}))
		var got Object
		json.Unmarshal(b, &got)
		if !reflect.DeepEqual(got, c.Summary) {
			t.Errorf("%s: %v != %v", c.Name, got, c.Summary)
		}
	}
}

type screen struct {
	devices []string
	err     error
}

func (s *screen) Available() bool { return true }
func (s *screen) Capture(_ context.Context, _ string, device string, full bool) ([]byte, error) {
	if !full {
		panic("expected full page")
	}
	s.devices = append(s.devices, device)
	return []byte(device), s.err
}
func TestFileAndPreviewTools(t *testing.T) {
	preview := &screen{}
	store := assets.NewStore(t.TempDir(), "http://localhost:7001")
	store.Temporary = t.TempDir()
	box := Toolbox{Options: []string{"candidate"}, Store: store, Preview: preview}
	run := func(name string, a Object) providers.Result {
		return box.Execute(context.Background(), providers.Call{Name: name, Arguments: a})
	}
	if run("screenshot_preview", nil).OK || run("edit_file", Object{}).OK {
		t.Fatal("empty file")
	}
	if r := run("create_file", Object{"content": "<html>one one</html>"}); !r.OK {
		t.Fatal(r)
	}
	r := run("edit_file", Object{"edits": []any{Object{"old_text": "one", "new_text": "two", "count": 2}}})
	if !r.OK || !strings.Contains(r.Updated, "two two") || r.Summary["firstChangedLine"] == nil || !strings.Contains(r.Summary["diff"].(string), "+<html>two two</html>") {
		t.Fatal(r)
	}
	if run("edit_file", Object{"old_text": "missing", "new_text": "new"}).OK || run("retrieve_option", Object{"option_number": 3}).OK || run("retrieve_option", Object{"index": 0}).Data["code"] != "candidate" {
		t.Fatal("option/edit bounds")
	}
	if r = run("screenshot_preview", Object{}); !r.OK || len(r.Media) != 2 || strings.Join(preview.devices, ",") != "desktop,mobile" {
		t.Fatal(r)
	}
	preview.err = errors.New("capture error")
	if run("screenshot_preview", nil).OK {
		t.Fatal("preview error lost")
	}
	id, e := store.Stage("data:image/png;base64,YQ==")
	if e != nil {
		t.Fatal(e)
	}
	r = run("save_assets", Object{"asset_ids": []any{id, "unknown", id}})
	if !r.OK || len(r.Media) != 1 || string(r.Media[0].Bytes) != "a" {
		t.Fatal(r)
	}
	for _, name := range []string{"generate_images", "extract_assets", "remove_backgrounds", "edit_images"} {
		if r := run(name, Object{}); r.OK || r.Data["error"] == nil {
			t.Fatal(name, r)
		}
	}
}
