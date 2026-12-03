package agent

import (
	"context"
	"fmt"
	"github.com/pmezard/go-difflib/difflib"
	"regexp"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/codegen"
	"screenshot-to-code/backend/internal/preview"
	"screenshot-to-code/backend/internal/providers"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Object = providers.Object
type Result = providers.Result
type File struct{ Path, Content string }
type Toolbox struct {
	File            File
	GenerateImages  bool
	Options, Images []string
	Store           assets.Store
	Replicate       assets.Replicate
	GeminiKey       string
	Detect          assets.Detector
	Preview         preview.Renderer
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	default:
		return fmt.Sprint(v)
	}
}
func shortened(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
func integer(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}
func failed(msg, short string) Result {
	return Result{Data: Object{"error": msg}, Summary: Object{"error": short}}
}
func cleaned(v any, unique bool) []string {
	var out []string
	seen := map[string]bool{}
	items, _ := v.([]any)
	for _, item := range items {
		value, ok := item.(string)
		s := strings.TrimSpace(value)
		if ok && s != "" && (!unique || !seen[s]) {
			out = append(out, s)
			seen[s] = true
		}
	}
	return out
}
func (t *Toolbox) Execute(ctx context.Context, c providers.Call) Result {
	args := c.Arguments
	if invalid, ok := args["INVALID_JSON"]; ok {
		r := failed("Tool arguments were invalid JSON.", "Invalid JSON tool arguments")
		r.Data["INVALID_JSON"] = text(invalid)
		return r
	}
	switch c.Name {
	case "create_file":
		content := text(args["content"])
		if content == "" {
			return failed("create_file requires non-empty content", "Missing content")
		}
		path := text(args["path"])
		if path == "" {
			path = t.File.Path
		}
		if path == "" {
			path = "index.html"
		}
		if html := codegen.ExtractHTML(content); html != "" {
			content = html
		}
		t.File = File{path, content}
		n := utf8.RuneCountInString(content)
		return Result{OK: true, Data: Object{"content": "Successfully created file at " + path + ".", "details": Object{"path": path, "contentLength": n}}, Summary: Object{"path": path, "contentLength": n, "preview": shortened(content, 320)}, Updated: content}
	case "edit_file":
		return t.edit(args)
	case "retrieve_option":
		return t.option(args)
	case "save_assets":
		return t.save(args)
	case "screenshot_preview":
		return t.capture(ctx)
	case "generate_images", "remove_backgrounds", "edit_images":
		return t.imageTools(ctx, c)
	case "extract_assets":
		return t.extract(ctx, args)
	default:
		return failed("Unknown tool: "+c.Name, "Unknown tool: "+c.Name)
	}
}

var hunk = regexp.MustCompile("(?m)^@@ [^+]+\\+([0-9]+)")

func keptLines(s string) []string {
	ls := strings.SplitAfter(s, "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	return ls
}
func editsOf(a Object) ([]any, bool) {
	if items, ok := a["edits"].([]any); ok && len(items) > 0 {
		return items, true
	}
	if v, exists := a["edits"]; exists && v != nil {
		if _, ok := v.([]any); !ok && text(v) != "" {
			return nil, false
		}
	}
	return []any{a}, true
}
func (t *Toolbox) edit(a Object) Result {
	before := t.File.Content
	if before == "" {
		return failed("No file exists yet. Call create_file first.", "No file to edit")
	}
	edits, ok := editsOf(a)
	if !ok {
		return failed("edits must be a list", "Invalid edits payload")
	}
	content := before
	details := []Object{}
	for _, item := range edits {
		e, _ := item.(Object)
		old, newText := text(e["old_text"]), text(e["new_text"])
		if old == "" {
			return failed("edit_file requires old_text", "Missing old_text")
		}
		count := 1
		if n, ok := integer(e["count"]); ok {
			count = n
		}
		occurrences := strings.Count(content, old)
		if count < 0 {
			count = occurrences
		}
		count = min(count, occurrences)
		if count == 0 {
			r := failed("old_text not found", "old_text not found")
			r.Data["old_text"] = old
			r.Summary["old_text"] = shortened(old, 160)
			return r
		}
		content = strings.Replace(content, old, newText, count)
		details = append(details, Object{"old_text": shortened(old, 140), "new_text": shortened(newText, 140), "replaced": count})
	}
	path := t.File.Path
	if path == "" {
		path = "index.html"
	}
	diff, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: keptLines(before), B: keptLines(content), FromFile: path, ToFile: path, Context: 3})
	if err != nil {
		return failed(err.Error(), "Cannot format diff")
	}
	var first *int
	if m := hunk.FindStringSubmatch(diff); len(m) > 1 {
		n, _ := strconv.Atoi(m[1])
		first = &n
	}
	t.File.Content = content
	return Result{OK: true, Data: Object{"content": "Successfully edited file at " + path + ".", "details": Object{"diff": diff, "firstChangedLine": first}}, Summary: Object{"path": path, "edits": details, "contentLength": utf8.RuneCountInString(content), "diff": diff, "firstChangedLine": first}, Updated: content}
}
func (t *Toolbox) option(a Object) Result {
	n, ok := integer(a["option_number"])
	if !ok {
		i, ok := integer(a["index"])
		if !ok {
			return failed("retrieve_option requires option_number", "Missing option_number")
		}
		n = i + 1
	}
	if n < 1 || n > len(t.Options) {
		r := failed("Option index out of range", "Option index out of range")
		r.Data["option_number"] = n
		r.Data["available"] = len(t.Options)
		r.Summary["available"] = len(t.Options)
		return r
	}
	code := t.Options[n-1]
	if strings.TrimSpace(code) == "" {
		r := failed("Option code is empty or unavailable", "Option code unavailable")
		r.Data["option_number"] = n
		return r
	}
	return Result{OK: true, Data: Object{"option_number": n, "code": code}, Summary: Object{"option_number": n, "contentLength": utf8.RuneCountInString(code), "preview": shortened(code, 200)}}
}
func (t *Toolbox) save(a Object) Result {
	raw, _ := a["asset_ids"].([]any)
	if len(raw) == 0 {
		return failed("save_assets requires a non-empty asset_ids list", "Missing asset_ids")
	}
	ids := cleaned(raw, true)
	if len(ids) == 0 {
		return failed("No valid asset IDs provided", "No valid asset_ids")
	}
	rows := []Object{}
	summary := []Object{}
	var attachments []providers.Media
	for _, id := range ids {
		row := Object{"asset_id": id, "public_url": nil, "content_type": nil, "status": "error"}
		if saved, err := t.Store.Promote(id); err == nil {
			row["status"] = "ok"
			row["public_url"] = saved.URL
			row["content_type"] = saved.MIME
			if b, m, ok := t.Store.Local(saved.URL); ok {
				attachments = append(attachments, providers.Media{Name: id, MIME: m, Bytes: b})
			}
		}
		rows = append(rows, row)
		summary = append(summary, Object{"asset_id": shortened(id, 100), "public_url": row["public_url"], "content_type": row["content_type"], "status": row["status"]})
	}
	return Result{OK: true, Data: Object{"images": rows}, Summary: Object{"images": summary}, Media: attachments}
}
func (t *Toolbox) capture(ctx context.Context) Result {
	if t.File.Content == "" {
		return failed("No file exists yet. Call create_file first.", "No file to screenshot")
	}
	if t.Preview == nil {
		return failed("Screenshot failed: Chromium unavailable", "Screenshot failed")
	}
	var info, thumbs []Object
	var parts []providers.Media
	for i, device := range []string{"desktop", "mobile"} {
		b, err := t.Preview.Capture(ctx, codegen.NormalizeBabel(t.File.Content), device, true)
		if err != nil {
			return failed("Screenshot failed: "+err.Error(), "Screenshot failed")
		}
		part := providers.Media{Name: "preview_" + device + ".png", MIME: "image/png", Bytes: b}
		parts = append(parts, part)
		info = append(info, Object{"viewport": device, "full_page": true, "image_part_index": i, "image_display_name": part.Name, "image_bytes": len(b)})
		thumbs = append(thumbs, Object{"viewport": device, "full_page": true, "image_part_index": i, "image_display_name": part.Name, "image_bytes": len(b), "image_url": part.DataURL(), "status": "ok"})
	}
	return Result{OK: true, Data: Object{"content": "Full-page desktop and mobile screenshots of the current preview are attached.", "details": Object{"screenshots": info}}, Summary: Object{"screenshots": thumbs, "status": "ok"}, Media: parts}
}
