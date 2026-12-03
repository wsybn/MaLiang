package evals

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/tidwall/gjson"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type difference struct {
	path        string
	left, right gjson.Result
}

func kind(v gjson.Result) string {
	switch {
	case v.IsObject():
		return "dict"
	case v.IsArray():
		return "list"
	case v.Type == gjson.String:
		return "str"
	case v.Type == gjson.Number:
		if strings.ContainsAny(v.Raw, ".eE") {
			return "float"
		}
		return "int"
	case v.IsBool():
		return "bool"
	default:
		return "NoneType"
	}
}
func keys(v gjson.Result) []string {
	var names []string
	v.ForEach(func(k, _ gjson.Result) bool { names = append(names, k.String()); return true })
	return names
}

// Keep integer digits for the prefix scan as well as the nested comparison.
// Python also compares booleans and integral floats numerically with integers.
func comparisonValue(v gjson.Result) any {
	switch {
	case v.IsObject():
		fields := make(map[string]any)
		v.ForEach(func(k, item gjson.Result) bool { fields[k.Str] = comparisonValue(item); return true })
		return fields
	case v.IsArray():
		items := []any{}
		v.ForEach(func(_, item gjson.Result) bool { items = append(items, comparisonValue(item)); return true })
		return items
	case v.Type == gjson.True:
		return json.Number("1")
	case v.Type == gjson.False:
		return json.Number("0")
	case kind(v) == "int":
		if v.Raw == "-0" {
			return json.Number("0")
		}
		return json.Number(v.Raw)
	case v.Type == gjson.Number && math.Trunc(v.Num) == v.Num:
		if v.Num == 0 {
			return json.Number("0")
		}
		return json.Number(strconv.FormatFloat(v.Num, 'f', 0, 64))
	default:
		return v.Value()
	}
}

func rawValue(v gjson.Result) json.RawMessage {
	if !v.Exists() {
		return nil
	}
	return json.RawMessage(v.Raw)
}

func diff(left, right gjson.Result, path string) *difference {
	if kind(left) != kind(right) {
		return &difference{path, left, right}
	}
	if left.IsObject() {
		a, b := keys(left), keys(right)
		lm, rm := left.Map(), right.Map()
		for i := 0; i < min(len(a), len(b)); i++ {
			if a[i] != b[i] {
				return &difference{path + "." + a[i], left, right}
			}
		}
		if len(a) != len(b) {
			n := min(len(a), len(b))
			var k string
			if len(a) > len(b) {
				k = a[n]
			} else {
				k = b[n]
			}
			return &difference{path + "." + k, lm[k], rm[k]}
		}
		for _, k := range a {
			if d := diff(lm[k], rm[k], path+"."+k); d != nil {
				return d
			}
		}
		return nil
	}
	if left.IsArray() {
		a, b := left.Array(), right.Array()
		for i := 0; i < min(len(a), len(b)); i++ {
			if d := diff(a[i], b[i], fmt.Sprintf("%s[%d]", path, i)); d != nil {
				return d
			}
		}
		if len(a) != len(b) {
			i := min(len(a), len(b))
			var x, y gjson.Result
			if i < len(a) {
				x = a[i]
			}
			if i < len(b) {
				y = b[i]
			}
			return &difference{fmt.Sprintf("%s[%d]", path, i), x, y}
		}
		return nil
	}
	if !reflect.DeepEqual(comparisonValue(left), comparisonValue(right)) {
		return &difference{path, left, right}
	}
	return nil
}
func truncated(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, "\n", "\\n"))
	if len(r) > n {
		return string(r[:n]) + "..."
	}
	return string(r)
}
func keyList(v gjson.Result) string {
	a := keys(v)
	sort.Strings(a)
	for i, k := range a {
		a[i] = "'" + strings.ReplaceAll(k, "'", "\\'") + "'"
	}
	return "[" + strings.Join(a, ", ") + "]"
}
func parts(v gjson.Result) string {
	result := []string{}
	for _, p := range v.Array() {
		t := p.Get("type").String()
		switch t {
		case "input_text", "text", "output_text", "summary_text":
			s := p.Get("text").String()
			result = append(result, fmt.Sprintf("%s(chars=%d preview='%s')", t, utf8.RuneCountInString(s), truncated(s, 80)))
		case "input_image", "image_url":
			u := p.Get("image_url")
			detail := p.Get("detail").String()
			if u.IsObject() {
				detail = u.Get("detail").String()
				u = u.Get("url")
			}
			if detail == "" {
				detail = "-"
			}
			result = append(result, fmt.Sprintf("%s(detail=%s url='%s')", t, detail, truncated(u.String(), 80)))
		default:
			if !p.IsObject() {
				result = append(result, kind(p))
			} else {
				if t == "" {
					t = "unknown"
				}
				result = append(result, t+"(keys="+keyList(p)+")")
			}
		}
	}
	return fmt.Sprintf("%d [%s]", len(result), strings.Join(result, "; "))
}
func outputSummary(raw string) string {
	if !gjson.Valid(raw) {
		return fmt.Sprintf("output_chars=%d preview='%s'", utf8.RuneCountInString(raw), truncated(raw, 120))
	}
	v := gjson.Parse(raw)
	if !v.IsObject() {
		return fmt.Sprintf("output_type=%s preview='%s'", kind(v), truncated(v.String(), 120))
	}
	if e := v.Get("error"); e.Exists() {
		return fmt.Sprintf("error='%s'", truncated(e.String(), 120))
	}
	var fields []string
	if s := v.Get("content").String(); s != "" {
		fields = append(fields, "content='"+truncated(s, 80)+"'")
	}
	d := v.Get("details")
	path := d.Get("path").String()
	patch := d.Get("diff").String()
	if path == "" {
		for _, line := range strings.Split(patch, "\n") {
			if strings.HasPrefix(line, "--- ") {
				path = strings.TrimSpace(line[4:])
				break
			}
		}
	}
	if path != "" {
		fields = append(fields, "path="+path)
	}
	if edits := d.Get("edits"); edits.IsArray() {
		fields = append(fields, fmt.Sprintf("edits=%d", len(edits.Array())))
	}
	for _, kv := range [][2]string{{"contentLength", "content_length"}, {"firstChangedLine", "first_changed_line"}} {
		if x := d.Get(kv[0]); kind(x) == "int" {
			fields = append(fields, kv[1]+"="+x.Raw)
		}
	}
	if patch != "" {
		fields = append(fields, fmt.Sprintf("diff_chars=%d", utf8.RuneCountInString(patch)), fmt.Sprintf("diff_lines=%d", strings.Count(patch, "\n")))
	}
	if len(fields) == 0 {
		return "keys=" + keyList(v)
	}
	return strings.Join(fields, " ")
}
func itemSummary(i int, v gjson.Result) string {
	pre := fmt.Sprintf("%02d ", i)
	if !v.IsObject() {
		return pre + "item_type=" + kind(v)
	}
	content := v.Get("content")
	if role := v.Get("role"); role.Exists() {
		pre += "role=" + role.String() + " "
		switch {
		case content.IsArray():
			return pre + "content_parts=" + parts(content)
		case !content.Exists() || content.Type == gjson.String:
			s := content.String()
			return fmt.Sprintf("%scontent=str chars=%d preview='%s'", pre, utf8.RuneCountInString(s), truncated(s, 120))
		default:
			return pre + "content_type=" + kind(content)
		}
	}
	t := v.Get("type").String()
	if t == "" {
		t = "unknown"
	}
	pre += "type=" + t
	id := v.Get("call_id").String()
	if id == "" {
		id = v.Get("id").String()
		if id == "" {
			id = "None"
		}
	}
	switch t {
	case "function_call", "custom_tool_call":
		args := v.Get("arguments").String()
		if t == "custom_tool_call" {
			args = v.Get("input").String()
		}
		return fmt.Sprintf("%s name=%s call_id=%s args_chars=%d preview='%s'", pre, v.Get("name").String(), id, utf8.RuneCountInString(args), truncated(args, 120))
	case "function_call_output":
		return pre + " call_id=" + id + " " + outputSummary(v.Get("output").String())
	case "message":
		if content.IsArray() {
			return pre + " role=unknown parts=" + parts(content)
		}
		return pre + " role=unknown content_type=" + kind(content)
	case "reasoning":
		s := v.Get("summary")
		if s.IsArray() {
			return pre + " summary_parts=" + parts(s)
		}
		return pre + " summary_type=" + kind(s)
	default:
		return pre + " keys=" + keyList(v)
	}
}
func parseItems(raw, side string) ([]gjson.Result, error) {
	if !gjson.Valid(raw) {
		var v any
		err := json.Unmarshal([]byte(raw), &v)
		return nil, fail(400, fmt.Sprintf("Invalid %s JSON: %v", side, err))
	}
	v := gjson.Parse(raw)
	if v.IsObject() {
		v = v.Get("input")
	}
	if !v.IsArray() {
		return nil, fail(400, "Invalid "+side+" payload: Expected a raw input array or a request payload with an 'input' list")
	}
	return v.Array(), nil
}
func pretty(v gjson.Result) string {
	var buf bytes.Buffer
	if json.Indent(&buf, []byte(v.Raw), "", "  ") != nil {
		return "null"
	}
	return buf.String()
}
func Compare(left, right string) (Object, error) {
	a, e := parseItems(left, "left")
	if e != nil {
		return nil, e
	}
	b, e := parseItems(right, "right")
	if e != nil {
		return nil, e
	}
	i := 0
	for i < min(len(a), len(b)) && (a[i].Raw == b[i].Raw || reflect.DeepEqual(comparisonValue(a[i]), comparisonValue(b[i]))) {
		i++
	}
	lines := []string{"OpenAI input comparison", fmt.Sprintf("common_prefix_items=%d", i), fmt.Sprintf("left_item_count=%d", len(a)), fmt.Sprintf("right_item_count=%d", len(b))}
	out := Object{"common_prefix_items": i, "left_item_count": len(a), "right_item_count": len(b), "difference": nil}
	if i == len(a) && i == len(b) {
		lines = append(lines, "difference=none")
	} else {
		var x, y gjson.Result
		ls, rs := fmt.Sprintf("%02d <missing>", i), fmt.Sprintf("%02d <missing>", i)
		if i < len(a) {
			x = a[i]
			ls = itemSummary(i, x)
		}
		if i < len(b) {
			y = b[i]
			rs = itemSummary(i, y)
		}
		path := fmt.Sprintf("input[%d]", i)
		if i < len(a) && i < len(b) {
			if d := diff(x, y, path); d != nil {
				path, x, y = d.path, d.left, d.right
			}
		}
		out["difference"] = Object{"item_index": i, "path": path, "left_summary": ls, "right_summary": rs, "left_value": rawValue(x), "right_value": rawValue(y)}
		lines = append(lines, fmt.Sprintf("first_different_item_index=%d", i), "first_different_path="+path, "left_summary="+ls, "right_summary="+rs, "left_value="+pretty(x), "right_value="+pretty(y))
	}
	out["formatted"] = strings.Join(lines, "\n")
	return out, nil
}
