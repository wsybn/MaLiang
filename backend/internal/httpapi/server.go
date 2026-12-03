package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"screenshot-to-code/backend/internal/evals"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/preview"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"sync"
)

const home = "<h3>Your backend is running correctly. Please open the front-end URL (default is http://localhost:5173) to use screenshot-to-code.</h3>"

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
}

func Detail(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"detail": message})
}

type Mux struct {
	http.Handler
	admission   sync.Mutex
	active      sync.WaitGroup
	stopping    context.Context
	stopSockets context.CancelFunc
	tasks       context.Context
	cancelTasks context.CancelFunc
}

func NewMux(db *storage.Database, browser preview.Renderer) *Mux {
	api := &Mux{}
	api.stopping, api.stopSockets = context.WithCancel(context.Background())
	api.tasks, api.cancelTasks = context.WithCancel(context.Background())
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			Detail(w, 405, "Method Not Allowed")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, home)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { Detail(w, 404, "Not Found") })
	registerMedia(mux, db.Config, browser)
	registerStorage(mux, db)
	service := generation.Service{DB: db, Browser: browser}
	api.registerGenerate(mux, service)
	registerEvals(mux, &evals.Suite{Generation: service})
	api.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/generate-code" && !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			Detail(w, 404, "Not Found")
			return
		}
		_, pattern := mux.Handler(r)
		if pattern != "/" {
			if r.Method == "HEAD" && !strings.HasPrefix(r.URL.Path, "/local-assets/") {
				w.Header().Set("Allow", "GET")
				Detail(w, 405, "Method Not Allowed")
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		probe := r.Clone(r.Context())
		for _, method := range []string{"GET", "POST", "PATCH", "PUT", "DELETE"} {
			probe.Method = method
			if _, p := mux.Handler(probe); p != "/" && p != "" {
				w.Header().Set("Allow", method)
				Detail(w, 405, "Method Not Allowed")
				return
			}
		}
		if trimmed := strings.TrimSuffix(r.URL.Path, "/"); trimmed != "" && trimmed != r.URL.Path {
			probe.Method = r.Method
			probe.URL.Path = trimmed
			if _, p := mux.Handler(probe); p != "/" && p != "" {
				http.Redirect(w, r, probe.URL.RequestURI(), http.StatusTemporaryRedirect)
				return
			}
		}
		Detail(w, 404, "Not Found")
	})
	return api
}

// CORS matches the browser-facing behavior of the original Starlette middleware.
func CORS(next http.Handler) http.Handler {
	const methods = "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Credentials", "true")
		reqMethod := r.Header.Get("Access-Control-Request-Method")
		if r.Method == http.MethodOptions && reqMethod != "" {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", methods)
			h.Set("Access-Control-Max-Age", "600")
			if allowed := r.Header.Get("Access-Control-Request-Headers"); allowed != "" {
				h.Set("Access-Control-Allow-Headers", allowed)
			}
			h.Set("Content-Type", "text/plain; charset=utf-8")
			for _, method := range strings.Split(methods, ", ") {
				if method == reqMethod {
					_, _ = io.WriteString(w, "OK")
					return
				}
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "Disallowed CORS method")
			return
		}
		if _, hasCookie := r.Header["Cookie"]; hasCookie {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
		} else {
			h.Set("Access-Control-Allow-Origin", "*")
		}
		next.ServeHTTP(w, r)
	})
}
