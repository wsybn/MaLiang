package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"screenshot-to-code/backend/internal/codegen"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrBudget = errors.New("Generation stopped: this variant exceeded its resource limit.")
var ErrEmpty = errors.New("Generation finished without producing any output.")

type Event struct {
	Type    string `json:"type"`
	Variant int    `json:"variantIndex"`
	Value   string `json:"value,omitempty"`
	Data    Object `json:"data,omitempty"`
	ID      string `json:"eventId,omitempty"`
}
type Engine struct {
	Tools    *Toolbox
	Model    model.Spec
	Recorder *storage.Recorder
	Send     func(Event)
	Variant  int
	preview  map[string]int
}

func (e *Engine) send(kind, value, id string, data Object) {
	if e.Send != nil {
		e.Send(Event{kind, e.Variant, value, data, id})
	}
}
func (e *Engine) eventID(kind string) string {
	return providers.NewID(fmt.Sprintf("%s-%d-", kind, e.Variant))
}
func (e *Engine) Seed(msgs []model.Message) {
	if e.Tools.File.Path == "" {
		e.Tools.File.Path = "index.html"
	}
	if e.Tools.File.Content != "" {
		return
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role == "assistant" && m.Text != "" {
			s := codegen.ExtractHTML(m.Text)
			if s == "" {
				s = m.Text
			}
			e.Tools.File.Content = s
			return
		}
	}
	if len(msgs) > 0 && msgs[0].Role == "system" {
		if _, s, ok := strings.Cut(msgs[0].Text, "Here is the code of the app:"); ok {
			e.Tools.File.Content = codegen.ExtractHTML(strings.TrimSpace(s))
		}
	}
}
func argString(raw any, key string) (string, bool) {
	if obj, ok := raw.(Object); ok {
		v := obj[key]
		return text(v), v != nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", false
	}
	var complete Object
	if json.Unmarshal([]byte(s), &complete) == nil {
		v := complete[key]
		return text(v), v != nil
	}
	_, s, ok = strings.Cut(s, "\""+key+"\"")
	if !ok {
		return "", false
	}
	_, s, ok = strings.Cut(s, ":")
	if !ok {
		return "", false
	}
	s, ok = strings.CutPrefix(strings.TrimSpace(s), "\"")
	if !ok {
		return "", false
	}
	end := len(s)
	escaped := false
	for i, c := range s {
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
		} else if c == '"' {
			end = i
			break
		}
	}
	s = s[:end]
	if escaped && end > 0 {
		s = s[:end-1]
	}
	var v string
	if json.Unmarshal([]byte("\""+s+"\""), &v) == nil {
		return v, true
	}
	return strings.NewReplacer("\\n", "\n", "\\r", "\r", "\\t", "\t", "\\\"", "\"", "\\\\", "\\").Replace(s), true
}
func (t *Toolbox) summary(c providers.Call) Object {
	a := c.Arguments
	path := text(a["path"])
	if path == "" {
		path = t.File.Path
	}
	switch c.Name {
	case "create_file":
		s := text(a["content"])
		return Object{"path": path, "contentLength": utf8.RuneCountInString(s), "preview": shortened(s, 200)}
	case "edit_file":
		edits, _ := editsOf(a)
		out := []Object{}
		for _, item := range edits {
			row, _ := item.(Object)
			out = append(out, Object{"old_text": shortened(text(row["old_text"]), 160), "new_text": shortened(text(row["new_text"]), 160), "count": row["count"]})
		}
		return Object{"path": path, "edits": out}
	case "retrieve_option":
		return Object{"option_number": a["option_number"], "index": a["index"]}
	case "edit_images":
		items, ok := a["edits"].([]any)
		out := []Object{}
		if !ok {
			return Object{"edits": out}
		}
		for _, item := range items {
			if row, ok := item.(Object); ok {
				aspect := text(row["aspect_ratio"])
				if aspect == "" {
					aspect = "match_input_image"
				}
				urls := []string{}
				if v, ok := row["image_urls"].([]any); ok {
					for _, u := range v {
						urls = append(urls, text(u))
					}
				}
				out = append(out, Object{"prompt": text(row["prompt"]), "image_urls": urls, "aspect_ratio": aspect})
			}
		}
		return Object{"count": len(items), "edits": out}
	case "generate_images", "remove_backgrounds", "extract_assets", "save_assets":
		field := map[string]string{"generate_images": "prompts", "remove_backgrounds": "image_urls", "extract_assets": "asset_descriptions", "save_assets": "asset_ids"}[c.Name]
		v := a[field]
		if v == nil && c.Name == "extract_assets" {
			v = a["descriptions"]
		}
		values := []string{}
		list, ok := v.([]any)
		if !ok && v != nil {
			return Object{field: values}
		}
		if v == nil && c.Name == "save_assets" {
			return Object{field: values}
		}
		for _, item := range list {
			values = append(values, text(item))
		}
		return Object{"count": len(values), field: values}
	default:
		return a
	}
}
func (e *Engine) Run(ctx context.Context, session providers.Session) (output string, err error) {
	defer func() { e.Recorder.End(ctx, output, err) }()
	e.preview = map[string]int{}
	var usage costs.Usage
	for range 30 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		aid, tid := e.eventID("assistant"), e.eventID("thinking")
		started := map[string]bool{}
		t, err := session.Stream(ctx, func(d providers.Delta) {
			id := d.ID
			switch d.Type {
			case "assistant_delta":
				id = aid
			case "thinking_delta":
				id = tid
			}
			e.Recorder.Delta(d, id)
			switch d.Type {
			case "assistant_delta", "thinking_delta":
				if d.Text != "" {
					kind := "assistant"
					if d.Type == "thinking_delta" {
						kind = "thinking"
					}
					e.send(kind, d.Text, id, nil)
				}
			case "tool_call_delta":
				if d.Name != "create_file" || id == "" {
					return
				}
				s, ok := argString(d.Arguments, "content")
				if !ok {
					return
				}
				length := utf8.RuneCountInString(s)
				if !started[id] {
					path, _ := argString(d.Arguments, "path")
					e.send("toolStart", "", id, Object{"name": d.Name, "input": e.Tools.summary(providers.Call{Name: "create_file", Arguments: Object{"path": path, "content": s}})})
					started[id] = true
				}
				if (e.preview[id] == 0 && length > 0) || length-e.preview[id] >= 40 {
					e.preview[id] = length
					e.send("setCode", s, "", nil)
				}
			}
		})
		if err != nil {
			return "", err
		}
		e.Recorder.Response(t)
		if t.Usage != nil {
			usage.Add(*t.Usage)
		}
		if len(t.Calls) == 0 {
			if e.Tools.File.Content != "" {
				return e.Tools.File.Content, nil
			}
			s := codegen.ExtractHTML(t.Text)
			if s == "" {
				return "", ErrEmpty
			}
			e.Tools.File.Content = s
			e.send("setCode", s, "", nil)
			e.Recorder.SetCode(utf8.RuneCountInString(s), "finalize")
			return s, nil
		}
		if cost := usage.Cost(e.Model.APIName); cost != nil && *cost > 3 {
			return "", ErrBudget
		}
		results := make([]providers.Executed, 0, len(t.Calls))
		for _, call := range t.Calls {
			id := call.ID
			if id == "" {
				id = e.eventID("tool")
			}
			if !started[id] {
				e.send("toolStart", "", id, Object{"name": call.Name, "input": e.Tools.summary(call)})
			}
			if call.Name == "create_file" {
				s, _ := argString(call.Arguments, "content")
				r := []rune(s)
				if n := e.preview[id]; len(r) > n {
					step := max(200, len(r)/18)
					for pos := n + step; pos < len(r); pos += step {
						e.send("setCode", string(r[:pos]), "", nil)
						select {
						case <-ctx.Done():
							return "", ctx.Err()
						case <-time.After(10 * time.Millisecond):
						}
					}
					e.send("setCode", s, "", nil)
					e.preview[id] = len(r)
					e.Recorder.SetCode(len(r), "stream_preview")
				}
			}
			e.Recorder.ToolStart(id, call)
			result := e.Tools.Execute(ctx, call)
			e.Recorder.ToolEnd(ctx, id, call, result)
			if result.Updated != "" {
				e.send("setCode", result.Updated, "", nil)
				e.Recorder.SetCode(utf8.RuneCountInString(result.Updated), "tool_result")
			}
			e.send("toolResult", "", id, Object{"name": call.Name, "output": result.Summary, "ok": result.OK})
			results = append(results, providers.Executed{Call: call, Result: result})
		}
		if err := session.Append(ctx, t, results); err != nil {
			return "", err
		}
	}
	return "", errors.New("Agent exceeded max tool turns")
}
