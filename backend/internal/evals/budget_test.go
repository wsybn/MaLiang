package evals

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEvalRetryPolicy(t *testing.T) {
	for _, budget := range []bool{false, true} {
		var n atomic.Int32
		service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			if !budget {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"temporary failure"}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: "+`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","name":"create_file","id":"a","call_id":"a","arguments":"{}"}}`+"\n\ndata: "+`{"type":"response.completed","response":{"usage":{"input_tokens":1000001}}}`+"\n\n")
		}))
		db, e := storage.Open(config.Config{Assets: t.TempDir(), OpenAIKey: "fixture", OpenAIBaseURL: service.URL})
		if e != nil {
			t.Fatal(e)
		}
		s := Suite{Generation: generation.Service{DB: db}}
		v := s.generateItem(context.Background(), Batch{Request: Request{Stack: "html_css"}}, "gpt-5.5 (high thinking)", WorkItem{File: "sample", Brief: "hello"}, "")
		service.Close()
		db.Close()
		if v.err == nil {
			t.Fatal("expected run failure")
		}
		if budget {
			if n.Load() != 1 || !strings.Contains(v.err.Error(), "resource limit") {
				t.Fatal(n.Load(), v.err)
			}
		} else if n.Load() != 3 || v.retries != 2 {
			t.Fatal(n.Load(), v.retries)
		}
	}
}
