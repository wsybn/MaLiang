package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"screenshot-to-code/backend/internal/evals"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/model"

	"strconv"
)

func registerEvals(m *http.ServeMux, s *evals.Suite) {
	m.HandleFunc("GET /eval_input_files", func(w http.ResponseWriter, r *http.Request) { v, e := s.Inputs(); respond(w, v, e) })
	m.HandleFunc("GET /models", func(w http.ResponseWriter, r *http.Request) {
		names := make([]string, len(model.All))
		for i, m := range model.All {
			names[i] = m.Name
		}
		JSON(w, 200, map[string][]string{"models": names, "stacks": generation.Stacks})
	})
	m.HandleFunc("GET /output_folders", func(w http.ResponseWriter, r *http.Request) { v, e := s.Folders(); respond(w, v, e) })
	m.HandleFunc("GET /evals", func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.Query().Has("folder") {
			missingQuery(w, "folder")
			return
		}
		v, e := s.Outputs([]string{r.URL.Query().Get("folder")}, false)
		respond(w, v, e)
	})
	m.HandleFunc("GET /best-of-n-evals", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var folders, names []string
		for i := 1; ; i++ {
			key := "folder" + strconv.Itoa(i)
			if !q.Has(key) {
				break
			}
			v := q.Get(key)
			folders = append(folders, v)
			names = append(names, filepath.Base(v))
		}
		if len(folders) == 0 {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(500)
			_, _ = w.Write([]byte("Internal Server Error"))
			return
		}
		v, e := s.Outputs(folders, true)
		respond(w, evals.Object{"evals": v, "folder_names": names}, e)
	})
	m.HandleFunc("POST /openai-input-compare", func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodyStrings(w, r, "left_json", "right_json")
		if !ok {
			return
		}
		v, e := evals.Compare(*b["left_json"], *b["right_json"])
		respond(w, v, e)
	})
	for _, path := range []string{"/run_evals", "/run_evals_stream"} {
		m.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var q evals.Request
			if !readBody(w, r, &q, "models", "stack") {
				return
			}
			stream := path == "/run_evals_stream"
			if stream && len(q.Models) == 0 {
				Detail(w, 400, "At least one model is required")
				return
			}
			prepare := s.Prepare
			if stream {
				prepare = s.PrepareStream
			}
			batch, e := prepare(q)
			if e != nil {
				respond(w, nil, e)
				return
			}
			if !stream {
				v, e := s.Run(r.Context(), batch, nil)
				respond(w, v, e)
				return
			}
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(200)
			flush := http.NewResponseController(w)
			_ = flush.Flush()
			enc := json.NewEncoder(w)
			enc.SetEscapeHTML(false)
			send := func(v evals.Object) {
				if enc.Encode(v) == nil {
					_ = flush.Flush()
				}
			}
			if _, e = s.Run(r.Context(), batch, send); e != nil && r.Context().Err() == nil {
				send(evals.Object{"type": "error", "message": e.Error()})
			}
		})
	}
	m.HandleFunc("GET /eval-sets", func(w http.ResponseWriter, r *http.Request) { v, e := s.ListSets(); respond(w, v, e) })
	m.HandleFunc("GET /eval-sets/{name}", func(w http.ResponseWriter, r *http.Request) { v, e := s.GetSet(r.PathValue("name")); respond(w, v, e) })
	m.HandleFunc("GET /eval-sets/{name}/images/{filename}", func(w http.ResponseWriter, r *http.Request) {
		f, e := s.Image(r.PathValue("name"), r.PathValue("filename"))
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
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
	m.HandleFunc("GET /eval-sessions", func(w http.ResponseWriter, r *http.Request) { v, e := s.Sessions(); respond(w, v, e) })
	m.HandleFunc("GET /eval-sessions/active", func(w http.ResponseWriter, r *http.Request) { v, e := s.Active(); respond(w, v, e) })
	m.HandleFunc("POST /eval-sessions", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Set  string `json:"eval_set"`
			Name string `json:"name"`
		}
		if !readBody(w, r, &b, "eval_set") {
			return
		}
		if _, e := s.GetSet(b.Set); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := s.CreateSession(b.Set, b.Name, false)
		respond(w, v, e)
	})
	m.HandleFunc("POST /eval-sessions/{id}/activate", func(w http.ResponseWriter, r *http.Request) { v, e := s.Activate(r.PathValue("id")); respond(w, v, e) })
	m.HandleFunc("GET /eval-sessions/{id}/matrix", func(w http.ResponseWriter, r *http.Request) { v, e := s.Matrix(r.PathValue("id")); respond(w, v, e) })
	m.HandleFunc("PUT /eval-sessions/{id}/model-order", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Models []string `json:"models"`
		}
		if !readBody(w, r, &b, "models") {
			return
		}
		e := s.ModelPrefs(r.PathValue("id"), b.Models, "", "", true)
		respond(w, evals.Object{"status": "ok"}, e)
	})
	m.HandleFunc("PUT /eval-sessions/{id}/model-notes", func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodyStrings(w, r, "model", "notes")
		if ok {
			e := s.ModelPrefs(r.PathValue("id"), nil, *b["model"], *b["notes"], false)
			respond(w, evals.Object{"status": "ok"}, e)
		}
	})
}
