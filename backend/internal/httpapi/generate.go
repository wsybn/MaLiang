package httpapi

import (
	"context"
	"github.com/gorilla/websocket"
	"net/http"
	"screenshot-to-code/backend/internal/agent"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/generation"
	"sync"
	"time"
)

// BeginShutdown closes admission before WaitGenerations can observe zero tasks.
func (m *Mux) BeginShutdown() {
	m.admission.Lock()
	defer m.admission.Unlock()
	m.stopSockets()
}

func (m *Mux) WaitGenerations() { m.active.Wait() }

func (m *Mux) CancelGenerations() { m.cancelTasks() }

func (m *Mux) admitGeneration() bool {
	m.admission.Lock()
	defer m.admission.Unlock()
	if m.stopping.Err() != nil {
		return false
	}
	m.active.Add(1)
	return true
}

func (m *Mux) registerGenerate(mux *http.ServeMux, service generation.Service) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux.HandleFunc("GET /generate-code", func(w http.ResponseWriter, r *http.Request) {
		if !m.admitGeneration() {
			Detail(w, http.StatusServiceUnavailable, "Server is shutting down")
			return
		}
		defer m.active.Done()
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		// The restart frame also wakes a connection waiting for its first message.
		restarted := make(chan struct{})
		closeForRestart := func() {
			_ = socket.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseServiceRestart, ""), time.Now().Add(time.Second))
			_ = socket.Close()
			close(restarted)
		}
		stopRestart := context.AfterFunc(m.stopping, closeForRestart)
		defer func() {
			if !stopRestart() {
				<-restarted
			} else if m.stopping.Err() != nil {
				closeForRestart()
			} else {
				_ = socket.Close()
			}
		}()
		ctx, cancel := context.WithCancel(m.tasks)
		defer cancel()
		var params map[string]any
		if err = socket.ReadJSON(&params); err != nil || m.stopping.Err() != nil {
			return
		}
		// Peer disconnects (including 4333) cancel generation during normal service.
		// A disconnect caused by our restart frame only ends socket I/O.
		cancelOnDisconnect := func() {
			if m.stopping.Err() == nil {
				cancel()
			}
		}
		go func() {
			defer cancelOnDisconnect()
			for {
				if _, _, err := socket.ReadMessage(); err != nil {
					return
				}
			}
		}()
		var mu sync.Mutex
		write := func(v any) {
			mu.Lock()
			defer mu.Unlock()
			if ctx.Err() != nil || m.stopping.Err() != nil {
				return
			}
			socket.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if err := socket.WriteJSON(v); err != nil {
				cancelOnDisconnect()
			}
		}
		err = service.Generate(ctx, params, assets.RequestBase(r), func(e agent.Event) {
			if e.Type == "variantError" && e.Value == "" {
				// An empty Python exception message is still present on the wire.
				write(struct {
					agent.Event
					Value string `json:"value"`
				}{e, e.Value})
				return
			}
			write(e)
		})
		if ctx.Err() != nil || m.stopping.Err() != nil {
			return
		}
		code := websocket.CloseNormalClosure
		if err != nil {
			code = 4332
			write(map[string]string{"type": "error", "value": err.Error()})
		}
		mu.Lock()
		defer mu.Unlock()
		_ = socket.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
	})
}
