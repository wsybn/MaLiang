package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/genai"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"reflect"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
	"strings"
	"testing"
)

func TestProviderCatalogueAndRequests(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/parity/model-requests.json")
	if err != nil {
		t.Fatal(err)
	}
	var models []struct {
		Name, Provider, API, Effort string
		Cost                        *float64
	}
	if err = json.Unmarshal(raw, &models); err != nil {
		t.Fatal(err)
	}
	if len(models) != len(model.All) {
		t.Fatal(len(models), len(model.All))
	}
	imageBytes, e := os.ReadFile("../../testdata/parity/reference.png")
	if e != nil {
		t.Fatal(e)
	}
	imageURL := Media{MIME: "image/png", Bytes: imageBytes}.DataURL()
	for _, row := range models {
		t.Run(row.Name, func(t *testing.T) {
			spec, ok := model.Lookup(row.Name)
			if !ok || spec.Effort != row.Effort || spec.Provider != row.Provider || spec.APIName != row.API {
				t.Fatal(spec, row)
			}
			var request Object
			client := &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
				if e := json.NewDecoder(r.Body).Decode(&request); e != nil {
					return nil, e
				}
				payload := ""
				switch spec.Provider {
				case "openai":
					payload = `{"type":"response.completed","response":{"usage":{"input_tokens":1463,"input_tokens_details":{"cached_tokens":123},"output_tokens":450,"total_tokens":1913}}}`
				case "anthropic":
					payload = `{"type":"message_start","message":{"usage":{"input_tokens":1340,"cache_read_input_tokens":123,"cache_creation_input_tokens":56}}}` + "\n\ndata: " + `{"type":"message_delta","usage":{"output_tokens":450}}`
				case "gemini":
					payload = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]}}],"usageMetadata":{"promptTokenCount":1463,"cachedContentTokenCount":123,"candidatesTokenCount":400,"thoughtsTokenCount":50,"totalTokenCount":1913}}`
				}
				return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + payload + "\n\n")), Request: r}, nil
			})}
			ctx := context.Background()
			s, e := New(ctx, Settings{Model: spec, Messages: []model.Message{{Role: "system", Text: "s"}, model.UserMedia("test", []string{imageURL})}, Tools: model.Tools(true, true, true, true), Key: "fixture", HTTP: client})
			if e != nil {
				t.Fatal(e)
			}
			turn, e := s.Stream(ctx, func(Delta) {})
			if e != nil {
				t.Fatal(e)
			}
			if turn.Usage == nil || turn.Usage.Input != 1340 || turn.Usage.Output != 450 || turn.Usage.CacheRead != 123 {
				t.Fatalf("usage %+v", turn.Usage)
			}
			u := costs.Usage{Input: 1340, Output: 450, CacheRead: 123, CacheWrite: 56, Total: 1969}
			price := u.Cost(row.API)
			if (price == nil) != (row.Cost == nil) || (price != nil && math.Abs(*price-*row.Cost) > 1e-12) {
				t.Fatal(price, row.Cost)
			}
			switch spec.Provider {
			case "openai":
				if request["model"] != row.API || request["prompt_cache_key"] != nil || obj(request, "reasoning")["effort"] != row.Effort || len(request["tools"].([]any)) != 9 {
					t.Fatal(row.Name, "request configuration")
				}
				expected := "high"
				if row.API == "gpt-5.5" || row.API == "gpt-5.6-sol" || row.API == "gpt-5.6-terra" || row.API == "gpt-6.1-sol" {
					expected = "original"
				}
				blocks := request["input"].([]any)[1].(Object)["content"].([]any)
				if blocks[0].(Object)["detail"] != expected {
					t.Fatal(blocks)
				}
			case "anthropic":
				tools := request["tools"].([]any)
				if len(tools) != 9 {
					t.Fatalf("received %d tools, want 9", len(tools))
				}
				for _, raw := range tools {
					tool := raw.(Object)
					if tool["eager_input_streaming"] != true {
						t.Errorf("tool %v: eager_input_streaming=%v", tool["name"], tool["eager_input_streaming"])
					}
				}
				if request["model"] != row.API || obj(request, "output_config")["effort"] != row.Effort || turn.Usage.CacheWrite != 56 {
					t.Fatal(request["model"], turn.Usage)
				}
			case "gemini":
				if turn.Text != "hi" || obj(obj(request, "generationConfig"), "thinkingConfig")["thinkingLevel"] != strings.ToUpper(row.Effort) {
					t.Fatal("Gemini thinking level", request["generationConfig"])
				}
			}
		})
	}
}
func TestToolMediaAcrossProviders(t *testing.T) {
	b, e := os.ReadFile("../../testdata/parity/reference.png")
	if e != nil {
		t.Fatal(e)
	}
	for _, m := range []Media{{}, {Bytes: b, URL: "https://media.test/a"}, {URL: "http://localhost:7001/a"}} {
		if m.validate() == nil {
			t.Fatal("ambiguous image source")
		}
	}
	media := []Media{{Name: "public", URL: "https://media.test/a.png"}, {Name: "crop", MIME: "image/png", Bytes: b}}
	result := Executed{Call: Call{ID: "call", Name: "save_assets"}, Result: Result{OK: true, Data: Object{"ok": true}, Media: media}}
	ctx := context.Background()
	settings := Settings{Key: "test", HTTP: &http.Client{}, Messages: []model.Message{{Role: "system", Text: "test"}}}
	o, e := newOpenAI(settings)
	if e != nil {
		t.Fatal(e)
	}
	if e = o.Append(ctx, Turn{}, []Executed{result}); e != nil {
		t.Fatal(e)
	}
	parts := o.items[len(o.items)-1]["output"].([]Object)
	if len(parts) != 3 || parts[1]["image_url"] != media[0].URL || parts[2]["image_url"] != media[1].DataURL() {
		t.Fatal(parts)
	}
	c, e := newAnthropic(settings)
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Append(ctx, Turn{}, []Executed{result}); e != nil {
		t.Fatal(e)
	}
	p := c.messages[1]["content"].([]Object)[0]["content"].([]Object)
	if obj(p[2], "source")["type"] != "url" || obj(p[4], "source")["type"] != "base64" {
		t.Fatal(p)
	}
	bad := result
	bad.Result.OK = false
	if e = c.Append(ctx, Turn{}, []Executed{bad}); e != nil {
		t.Fatal(e)
	}
	if _, ok := c.messages[3]["content"].([]Object)[0]["content"].(string); !ok {
		t.Fatal("failed result included images")
	}
	g, e := newGemini(ctx, settings)
	if e != nil {
		t.Fatal(e)
	}
	g.mediaClient = &http.Client{Transport: gatewayTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})}
	e = g.Append(ctx, Turn{Native: &genai.Content{Role: "model", Parts: []*genai.Part{{Text: "done"}}}}, []Executed{result})
	if e != nil {
		t.Fatal(e)
	}
	response := g.contents[len(g.contents)-1].Parts[0].FunctionResponse
	if len(response.Parts) != 2 || response.ID != "call" || !bytes.Equal(response.Parts[0].InlineData.Data, b) || !bytes.Equal(response.Parts[1].InlineData.Data, b) {
		t.Fatal(response)
	}
}

func TestMissingTokenUsage(t *testing.T) {
	for _, tc := range []struct {
		provider, payload string
		want              *costs.Usage
	}{
		{"openai", `{"type":"response.completed","response":{}}`, &costs.Usage{}},
		{"openai", `{"type":"response.completed","response":{"usage":{"input_tokens":9,"total_tokens":9}}}`, &costs.Usage{Input: 9, Total: 9}},
		{"anthropic", `{"type":"message_start","message":{}}`, &costs.Usage{}},
		{"anthropic", `{"type":"message_start","message":{"usage":{"input_tokens":9}}}`, &costs.Usage{Input: 9, Total: 9}},
		{"gemini", `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}]}`, nil},
		{"gemini", `{"usageMetadata":{"promptTokenCount":9,"totalTokenCount":9}}`, &costs.Usage{Input: 9, Total: 9}},
		{"gemini", `{"usageMetadata":{"cachedContentTokenCount":null}}`, &costs.Usage{}},
	} {
		var spec model.Spec
		for _, s := range model.All {
			if s.Provider == tc.provider {
				spec = s
				break
			}
		}
		c := &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Status: "200 OK", Request: r, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + tc.payload + "\n\n"))}, nil
		})}
		s, err := New(t.Context(), Settings{Model: spec, Key: "fixture", HTTP: c, Messages: []model.Message{{Role: "system", Text: "fixture"}}})
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.Stream(t.Context(), func(Delta) {})
		if err != nil || !reflect.DeepEqual(res.Usage, tc.want) {
			t.Fatal(tc.provider, res.Usage, tc.want, err)
		}
	}
}
func TestModelImageBounds(t *testing.T) {
	var buf bytes.Buffer
	if e := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2401, 2))); e != nil {
		t.Fatal(e)
	}
	raw := Media{MIME: "image/png", Bytes: buf.Bytes()}.DataURL()
	if fitPatches(raw, 30000) != raw || fitPatches(raw, 8) == raw {
		t.Fatal("patch budget")
	}
	c := claude{}
	parts := []Object{}
	for range 20 {
		block, e := claudeImage(raw, 7990)
		if e != nil {
			t.Fatal(e)
		}
		parts = append(parts, block)
	}
	c.messages = []Object{{"content": parts}}
	if e := c.limitImages(); e != nil {
		t.Fatal(e)
	}
	if obj(parts[0], "source")["media_type"] != "image/png" {
		t.Fatal("resized at 20 images")
	}
	block, _ := claudeImage(raw, 7990)
	c.messages = append(c.messages, Object{"content": []Object{{"content": []Object{block}}}})
	if e := c.limitImages(); e != nil {
		t.Fatal(e)
	}
	for _, b := range append(parts, block) {
		if obj(b, "source")["media_type"] != "image/jpeg" {
			t.Fatal("history exceeds dimension limit")
		}
	}
}
func TestSSEEventBoundary(t *testing.T) {
	const first = `data: {"delta":"one"}`
	const last = `data: {"delta":"two"}`
	for _, eol := range []string{"\n", "\r\n", "\r"} {
		for _, tail := range []string{"", eol, eol + eol} {
			stream := first + eol + eol + last + tail
			resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(stream))}
			var deltas []string
			err := eventStream(resp, "[DONE]", func(event Object) error {
				deltas = append(deltas, str(event, "delta"))
				return nil
			})
			want := []string{"one"}
			if tail == eol+eol {
				want = append(want, "two")
			}
			if err != nil || !reflect.DeepEqual(deltas, want) {
				t.Errorf("EOL %q, final separator %q: got %v, error %v, want %v", eol, tail, deltas, err, want)
			}
		}
	}
}

func TestOpenAIErrorAfterOutput(t *testing.T) {
	for _, tc := range []struct{ payload, message string }{
		{`{"error":{"message":"fixture stopped","code":"fixture_failure"}}`, "fixture stopped"},
		{`{"error":{"code":"fixture_failure"}}`, "An error occurred during streaming"},
		{`{"error":{"message":3}}`, "An error occurred during streaming"},
		{`{"error":"upstream disconnected"}`, "An error occurred during streaming"},
		{`{"error":" "}`, "An error occurred during streaming"},
		{`{"error":""}`, ""},
		{`{"type":"response.failed","error":null}`, ""},
		{`{"type":"response.failed","error":[]}`, ""},
		{`{"type":"response.failed","error":["failure"]}`, "An error occurred during streaming"},
		{`{"type":"error","error":{"message":"fixture stopped"}}`, "fixture stopped"},
		{`{"error":null}`, ""},
		{`{"error":{}}`, ""},
		{`{}`, ""},
	} {
		stream := "data: " + `{"type":"response.output_text.delta","delta":"<html>partial"}` + "\n\ndata: " + tc.payload + "\n\n"
		state := openAIStream{}
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(stream))}
		err := eventStream(resp, "[DONE]", func(e Object) error { return state.consume(e, func(Delta) {}) })
		if state.turn.Text != "<html>partial" {
			t.Fatal("fixture did not deliver the partial output")
		}
		if tc.message == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.payload, err)
			}
		} else if err == nil || err.Error() != tc.message {
			t.Errorf("%s: error = %v, want %q", tc.payload, err, tc.message)
		}
	}
}

func TestStreamDeltas(t *testing.T) {
	state := openAIStream{items: map[int]Object{}, ids: map[string]string{}, calls: map[string]Object{}}
	var deltas []string
	collect := func(d Delta) { deltas = append(deltas, d.Type+":"+d.Text) }
	raw, e := os.ReadFile("../../testdata/parity/responses-stream.json")
	if e != nil {
		t.Fatal(e)
	}
	var fixture struct {
		Events []Object
		Text   string
	}
	if e = json.Unmarshal(raw, &fixture); e != nil {
		t.Fatal(e)
	}
	for _, v := range fixture.Events {
		if e = state.consume(v, collect); e != nil {
			t.Fatal(e)
		}
	}
	if state.finish().Text != fixture.Text {
		t.Fatal(state.turn)
	}
	n := len(deltas)
	state.consume(Object{"type": "response.reasoning_summary_part.done", "part": Object{"text": "Reviewing"}}, collect)
	if len(deltas) != n {
		t.Fatal("duplicate summary")
	}
	state = openAIStream{}
	deltas = nil
	for _, kind := range []string{"added", "done"} {
		state.consume(Object{"type": "response.reasoning_summary_part." + kind, "part": Object{"text": "planning"}}, collect)
	}
	if !reflect.DeepEqual(deltas, []string{"thinking_delta:planning"}) {
		t.Fatal(fmt.Sprint(deltas))
	}
}
