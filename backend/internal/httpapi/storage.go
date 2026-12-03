package httpapi

import (
	"encoding/json"
	"net/http"
	"screenshot-to-code/backend/internal/storage"
	"strconv"
	"strings"
)

func respond(w http.ResponseWriter, value any, err error) {
	if err != nil {
		status, msg := storage.HTTPError(err)
		Detail(w, status, msg)
		return
	}
	JSON(w, 200, value)
}
func missingQuery(w http.ResponseWriter, key string) {
	JSON(w, 422, map[string]any{"detail": []any{map[string]any{"type": "missing", "loc": []string{"query", key}, "msg": "Field required", "input": nil}}})
}
func registerStorage(m *http.ServeMux, d *storage.Database) {
	m.HandleFunc("GET /api/design-systems", func(w http.ResponseWriter, r *http.Request) { v, e := d.Designs(); respond(w, v, e) })
	m.HandleFunc("POST /api/design-systems", func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodyStrings(w, r, "name", "content")
		if !ok {
			return
		}
		v, e := d.ChangeDesign("", b["name"], b["content"], false)
		respond(w, v, e)
	})
	m.HandleFunc("PATCH /api/design-systems/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodyStrings(w, r, "name?", "content?")
		if !ok {
			return
		}
		v, e := d.ChangeDesign(r.PathValue("id"), b["name"], b["content"], false)
		respond(w, v, e)
	})
	m.HandleFunc("DELETE /api/design-systems/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, e := d.ChangeDesign(r.PathValue("id"), nil, nil, true)
		if e != nil {
			respond(w, nil, e)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /agent-runs", func(w http.ResponseWriter, r *http.Request) {
		n := 200
		if s := r.URL.Query().Get("limit"); r.URL.Query().Has("limit") {
			var err error
			n, err = strconv.Atoi(s)
			if err != nil {
				invalidNumber(w, "query", "limit", s)
				return
			}
		}
		v, e := d.ListRuns(n)
		respond(w, v, e)
	})
	m.HandleFunc("GET /agent-runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		deltas := false
		if s := r.URL.Query().Get("include_stream_deltas"); r.URL.Query().Has("include_stream_deltas") {
			input, _ := json.Marshal(s)
			if !parseBoolean(input, &deltas) {
				JSON(w, 422, map[string]any{"detail": []any{map[string]any{"loc": []string{"query", "include_stream_deltas"}, "type": "bool_parsing", "msg": "Input should be a valid boolean, unable to interpret input", "input": s}}})
				return
			}
		}
		v, e := d.Detail(r.PathValue("id"), deltas)
		respond(w, v, e)
	})
	serveOutput := func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("filename")
		f, e := d.Output(r.PathValue("id"), name)
		if e != nil {
			respond(w, nil, e)
			return
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil {
			respond(w, nil, e)
			return
		}
		if name == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			name = "final.html"
		}
		http.ServeContent(w, r, name, st.ModTime(), f)
	}
	m.HandleFunc("GET /agent-runs/{id}/output", serveOutput)
	m.HandleFunc("GET /agent-runs/{id}/assets/{filename}", serveOutput)
	m.HandleFunc("GET /prompt-reports", func(w http.ResponseWriter, r *http.Request) { v, e := d.Reports(); respond(w, v, e) })
	m.HandleFunc("GET /prompt-reports/content", func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.Query().Has("filename") {
			missingQuery(w, "filename")
			return
		}
		v, e := d.Report(r.URL.Query().Get("filename"))
		respond(w, v, e)
	})
	for _, kind := range []string{"agent-runs", "prompt-reports"} {
		m.HandleFunc("POST /"+kind+"/prune", func(w http.ResponseWriter, r *http.Request) {
			b, ok := objectBody(w, r)
			if !ok {
				return
			}
			days := 7
			if raw, ok := b["max_age_days"]; ok {
				var err *fieldError
				days, err = intField("max_age_days", raw)
				if err != nil {
					validationErrors(w, []fieldError{*err})
					return
				}
			}
			v, e := d.Prune(days, kind == "agent-runs")
			respond(w, v, e)
		})
	}
}
func invalidNumber(w http.ResponseWriter, section, key string, input any) {
	JSON(w, 422, map[string]any{"detail": []any{map[string]any{"loc": []string{section, key}, "msg": "Input should be a valid integer, unable to parse string as an integer", "type": "int_parsing", "input": input}}})
}
func intField(name string, raw json.RawMessage) (int, *fieldError) {
	loc := []any{"body", name}
	var n int
	switch {
	case string(raw) == "true":
		return 1, nil
	case string(raw) == "false":
		return 0, nil
	case string(raw) == "null", raw[0] == '{', raw[0] == '[':
		return 0, &fieldError{"int_type", loc, "Input should be a valid integer", raw}
	case raw[0] == '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if n, e := strconv.Atoi(strings.TrimSpace(s)); e == nil {
				return n, nil
			}
		}
		return 0, &fieldError{"int_parsing", loc, "Input should be a valid integer, unable to parse string as an integer", raw}
	case json.Unmarshal(raw, &n) == nil:
		return n, nil
	default:
		f, e := strconv.ParseFloat(string(raw), 64)
		if e == nil && float64(int(f)) == f {
			return int(f), nil
		}
		return 0, &fieldError{"int_from_float", loc, "Input should be a valid integer, got a number with a fractional part", raw}
	}
}
