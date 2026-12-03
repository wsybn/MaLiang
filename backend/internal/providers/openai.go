package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"time"

	ai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"screenshot-to-code/backend/internal/costs"
)

type openAI struct {
	s      Settings
	client ai.Client
	items  []Object
	tools  []Object
	detail string
}

// The Python SDK reports this class name in the persisted run error.
var ErrOpenAIReadTimeout = errors.New("httpx.ReadTimeout")

const openAIReadTimeout = 10 * time.Minute

// Share the connection pool across ordinary generation sessions.
var defaultOpenAITransport = openAITransport(http.DefaultTransport.(*http.Transport))

func openAITransport(base *http.Transport) *http.Transport {
	transport := base.Clone()
	transport.ResponseHeaderTimeout = openAIReadTimeout
	return transport
}

// OpenAIHeaderTimeoutError preserves the transport cause and the Python SDK's message.
type OpenAIHeaderTimeoutError struct{ cause error }

func (e *OpenAIHeaderTimeoutError) Error() string { return "Request timed out." }
func (e *OpenAIHeaderTimeoutError) Unwrap() error { return e.cause }

func openAIRequestError(err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) && requestErr.Timeout() {
		// net/http keeps its HTTP/1 and HTTP/2 header timeout errors private.
		switch requestErr.Err.Error() {
		case "net/http: timeout awaiting response headers", "http2: timeout awaiting response headers":
			return &OpenAIHeaderTimeoutError{cause: err}
		}
	}
	return err
}

type OpenAIStreamError string

func (e OpenAIStreamError) Error() string { return string(e) }

func streamErrorPresent(raw any) bool {
	switch v := raw.(type) {
	case Object:
		return len(v) > 0
	case []any:
		return len(v) > 0
	case string:
		return v != ""
	case float64:
		return v != 0
	case bool:
		return v
	default:
		return false
	}
}

type openAIResponseBody struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
}

func (b *openAIResponseBody) Read(p []byte) (int, error) {
	// Time just the underlying read. Parsing a frame or executing its callback
	// can take arbitrarily long without consuming the next read's allowance.
	timer := time.AfterFunc(openAIReadTimeout, func() { b.cancel(ErrOpenAIReadTimeout) })
	n, err := b.ReadCloser.Read(p)
	if !timer.Stop() {
		<-b.ctx.Done()
	}
	if cause := context.Cause(b.ctx); cause != nil {
		return 0, cause
	}
	return n, err
}

func newOpenAI(s Settings) (*openAI, error) {
	session := &openAI{s: s, detail: "high"}
	switch s.Model.APIName {
	case "gpt-5.5", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-6.1-sol":
		session.detail = "original"
	}
	opts := []option.RequestOption{option.WithAPIKey(s.Key), option.WithHTTPClient(s.HTTP)}
	base := s.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	opts = append(opts, option.WithBaseURL(base))
	// Execute raw Responses requests with the resolved credential only. NewClient
	// also imports process-wide custom headers and credentials from the environment.
	session.client = ai.Client{Options: opts}
	for _, m := range s.Messages {
		row := Object{"role": m.Role, "content": m.Text}
		if m.Parts != nil {
			parts := make([]Object, 0, len(m.Parts))
			for _, p := range m.Parts {
				if p.Type == "text" {
					parts = append(parts, Object{"type": "input_text", "text": p.Text})
				} else if p.Image != nil {
					parts = append(parts, session.image(p.Image.URL))
				}
			}
			row["content"] = parts
		}
		session.items = append(session.items, row)
	}
	for _, tool := range s.Tools {
		session.tools = append(session.tools, Object{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.StrictParameters, "strict": true})
	}
	return session, nil
}
func (o *openAI) image(url string) Object {
	if o.s.Model.APIName == "gpt-6.1-sol" {
		url = fitPatches(url, 30000)
	}
	return Object{"type": "input_image", "image_url": url, "detail": o.detail}
}
func (o *openAI) Stream(ctx context.Context, send func(Delta)) (Turn, error) {
	p := Object{"model": o.s.Model.APIName, "input": o.items, "tools": o.tools, "tool_choice": "auto", "stream": true, "max_output_tokens": 50000}
	if o.s.Model.Effort != "" {
		p["reasoning"] = Object{"effort": o.s.Model.Effort, "summary": "auto"}
	}
	if o.s.Model.APIName == "gpt-5.4-2026-03-05" {
		p["prompt_cache_retention"] = "24h"
	}
	o.s.request(p)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var resp *http.Response
	if err := o.client.Post(ctx, "responses", p, &resp); err != nil {
		return Turn{}, openAIRequestError(err)
	}
	if resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body = &openAIResponseBody{ReadCloser: resp.Body, ctx: ctx, cancel: cancel}
	}
	state := openAIStream{items: map[int]Object{}, ids: map[string]string{}, calls: map[string]Object{}}
	err := eventStream(resp, "[DONE]", func(e Object) error { return state.consume(e, send) })
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return state.finish(), err
}

type openAIStream struct {
	turn        Turn
	items       map[int]Object
	ids         map[string]string
	calls       map[string]Object
	order       []string
	reasonDelta bool
	lastReason  string
}

func (s *openAIStream) call(id string) Object {
	if c, ok := s.calls[id]; ok {
		return c
	}
	c := Object{"call_id": id}
	s.calls[id] = c
	s.order = append(s.order, id)
	return c
}
func (s *openAIStream) consume(e Object, send func(Delta)) error {
	kind := str(e, "type")
	if streamErrorPresent(e["error"]) {
		message := str(obj(e, "error"), "message")
		if message == "" {
			message = "An error occurred during streaming"
		}
		return OpenAIStreamError(message)
	}
	delta := str(e, "delta")
	switch kind {
	case "error":
		return errors.New("model stream error: " + str(obj(e, "error"), "message"))
	case "response.output_text.delta":
		if delta != "" {
			s.turn.Text += delta
			send(Delta{Type: "assistant_delta", Text: delta})
		}
	case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		if delta != "" {
			if kind == "response.reasoning_summary_text.delta" {
				s.reasonDelta = true
			}
			send(Delta{Type: "thinking_delta", Text: delta})
		}
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done":
		text := str(obj(e, "part"), "text")
		if !s.reasonDelta && text != "" && text != s.lastReason {
			s.lastReason = text
			send(Delta{Type: "thinking_delta", Text: text})
		}
	case "response.completed":
		u := obj(obj(e, "response"), "usage")
		cached := count(obj(u, "input_tokens_details"), "cached_tokens")
		s.turn.Usage = &costs.Usage{Input: count(u, "input_tokens") - cached, Output: count(u, "output_tokens"), CacheRead: cached, Total: count(u, "total_tokens")}
	case "response.output_item.done", "response.output_item.added":
		item := obj(e, "item")
		if item == nil {
			break
		}
		i := int(count(e, "output_index"))
		s.items[i] = item
		if str(item, "type") == "function_call" || str(item, "type") == "custom_tool_call" {
			id := str(item, "call_id")
			itemID := str(item, "id")
			if id == "" {
				id = itemID
			}
			if id == "" {
				break
			}
			s.ids[itemID] = id
			c := s.call(id)
			c["name"] = item["name"]
			args := item["arguments"]
			if args == nil {
				args = item["input"]
			}
			if args != nil && args != "" {
				c["arguments"] = args
				if kind == "response.output_item.added" {
					send(Delta{Type: "tool_call_delta", ID: id, Name: str(c, "name"), Arguments: args})
				}
			}
		}
	case "response.function_call_arguments.delta", "response.custom_tool_call_input.delta", "response.mcp_call_arguments.delta",
		"response.function_call_arguments.done", "response.custom_tool_call_input.done", "response.mcp_call_arguments.done":
		itemID := str(e, "item_id")
		id := str(e, "call_id")
		if id != "" {
			s.ids[itemID] = id
		} else {
			id = s.ids[itemID]
			if id == "" {
				id = itemID
			}
		}
		if id == "" {
			break
		}
		c := s.call(id)
		if n := str(e, "name"); n != "" {
			c["name"] = n
		}
		if len(kind) > 6 && kind[len(kind)-6:] == ".delta" {
			if delta == "" {
				delta = str(e, "input")
			}
			c["arguments"] = str(c, "arguments") + delta
		} else {
			if final := e["arguments"]; final != nil {
				c["arguments"] = final
			} else if v := e["input"]; v != nil {
				c["arguments"] = v
			}
			if item := s.items[int(count(e, "output_index"))]; item != nil {
				item["arguments"] = c["arguments"]
				item["call_id"] = id
				item["name"] = c["name"]
			}
		}
		send(Delta{Type: "tool_call_delta", ID: id, Name: str(c, "name"), Arguments: c["arguments"]})
	}
	return nil
}
func (s *openAIStream) finish() Turn {
	indices := make([]int, 0, len(s.items))
	for i := range s.items {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	var native []Object
	makeCall := func(c Object) Call {
		id := str(c, "call_id")
		if id == "" {
			id = str(c, "id")
		}
		if id == "" {
			id = NewID("call-")
		}
		name := str(c, "name")
		if name == "" {
			name = "unknown_tool"
		}
		args := c["arguments"]
		if args == nil {
			args = c["input"]
		}
		return Call{id, name, parseArgs(args)}
	}
	for _, i := range indices {
		it := s.items[i]
		native = append(native, it)
		if str(it, "type") == "function_call" || str(it, "type") == "custom_tool_call" {
			s.turn.Calls = append(s.turn.Calls, makeCall(it))
		}
	}
	if len(s.turn.Calls) == 0 {
		for _, id := range s.order {
			s.turn.Calls = append(s.turn.Calls, makeCall(s.calls[id]))
		}
	}
	s.turn.Native = native
	return s.turn
}
func (o *openAI) Append(ctx context.Context, t Turn, results []Executed) error {
	native, _ := t.Native.([]Object)
	o.items = append(o.items, native...)
	for _, x := range results {
		raw, err := json.Marshal(x.Result.Data)
		if err != nil {
			return err
		}
		var output any = string(raw)
		if x.Result.OK && len(x.Result.Media) > 0 {
			parts := []Object{{"type": "input_text", "text": string(raw)}}
			for _, part := range x.Result.Media {
				if err := part.validate(); err != nil {
					return err
				}
				parts = append(parts, o.image(part.DataURL()))
			}
			output = parts
		}
		o.items = append(o.items, Object{"type": "function_call_output", "call_id": x.Call.ID, "output": output})
	}
	return nil
}
