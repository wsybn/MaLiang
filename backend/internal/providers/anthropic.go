package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"screenshot-to-code/backend/internal/costs"
)

type claude struct {
	s               Settings
	client          anthropic.Client
	messages, tools []Object
	system          string
}

func newAnthropic(s Settings) (*claude, error) {
	c := &claude{s: s, client: anthropic.NewClient(option.WithAPIKey(s.Key), option.WithHTTPClient(s.HTTP)), system: s.Messages[0].Text}
	for _, t := range s.Tools {
		c.tools = append(c.tools, Object{"name": t.Name, "description": t.Description, "input_schema": t.Parameters, "eager_input_streaming": true})
	}
	for _, m := range s.Messages[1:] {
		row := Object{"role": m.Role, "content": m.Text}
		if m.Parts != nil {
			var parts []Object
			for _, p := range m.Parts {
				if p.Image == nil {
					parts = append(parts, Object{"type": "text", "text": p.Text})
				} else {
					b, err := claudeImage(p.Image.URL, 7990)
					if err != nil {
						return nil, err
					}
					parts = append(parts, b)
				}
			}
			row["content"] = parts
		}
		c.messages = append(c.messages, row)
	}
	return c, nil
}
func (c *claude) limitImages() error {
	var images []Object
	var collect func([]Object)
	collect = func(parts []Object) {
		for _, p := range parts {
			if str(p, "type") == "image" {
				images = append(images, p)
			}
			if nested, ok := p["content"].([]Object); ok {
				collect(nested)
			}
		}
	}
	collect(c.messages)
	if len(images) <= 20 {
		return nil
	}
	for _, item := range images {
		source := obj(item, "source")
		if str(source, "type") != "base64" {
			continue
		}
		image, err := claudeImage("data:"+str(source, "media_type")+";base64,"+str(source, "data"), 2000)
		if err != nil {
			return err
		}
		item["source"] = image["source"]
	}
	return nil
}
func (c *claude) Stream(ctx context.Context, send func(Delta)) (Turn, error) {
	var t Turn
	if err := c.limitImages(); err != nil {
		return t, err
	}
	p := Object{"model": c.s.Model.APIName, "max_tokens": 50000, "system": c.system, "messages": c.messages, "tools": c.tools, "cache_control": Object{"type": "ephemeral"}, "thinking": Object{"type": "adaptive"}, "output_config": Object{"effort": c.s.Model.Effort}}
	c.s.request(p)
	p["stream"] = true
	var resp *http.Response
	if err := c.client.Post(ctx, "v1/messages", p, &resp); err != nil {
		return t, err
	}
	blocks := map[int]Object{}
	buffers := map[int]string{}
	usage := costs.Usage{}
	err := eventStream(resp, "", func(e Object) error {
		idx := int(count(e, "index"))
		kind := str(e, "type")
		delta := obj(e, "delta")
		switch kind {
		case "error":
			return errors.New("model stream error: " + str(obj(e, "error"), "message"))
		case "message_start":
			u := obj(obj(e, "message"), "usage")
			usage.Input = count(u, "input_tokens")
			usage.Output = count(u, "output_tokens")
			usage.CacheRead = count(u, "cache_read_input_tokens")
			usage.CacheWrite = count(u, "cache_creation_input_tokens")
		case "message_delta":
			if u := obj(e, "usage"); u != nil {
				usage.Output = count(u, "output_tokens")
			}
		case "content_block_start":
			block := obj(e, "content_block")
			if str(block, "type") == "tool_use" {
				blocks[idx] = block
				if args := obj(block, "input"); len(args) > 0 {
					send(Delta{Type: "tool_call_delta", ID: str(block, "id"), Name: str(block, "name"), Arguments: args})
				}
			}
		case "content_block_delta":
			switch str(delta, "type") {
			case "text_delta":
				v := str(delta, "text")
				t.Text += v
				send(Delta{Type: "assistant_delta", Text: v})
			case "thinking_delta":
				send(Delta{Type: "thinking_delta", Text: str(delta, "thinking")})
			case "input_json_delta":
				if b := blocks[idx]; b != nil {
					buffers[idx] += str(delta, "partial_json")
					send(Delta{Type: "tool_call_delta", ID: str(b, "id"), Name: str(b, "name"), Arguments: buffers[idx]})
				}
			}
		}
		return nil
	})
	usage.Total = usage.Input + usage.Output + usage.CacheRead + usage.CacheWrite
	t.Usage = &usage
	var indices []int
	for i := range blocks {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	for _, i := range indices {
		b := blocks[i]
		args := b["input"]
		if buffers[i] != "" {
			args = buffers[i]
		}
		t.Calls = append(t.Calls, Call{str(b, "id"), str(b, "name"), parseArgs(args)})
	}
	return t, err
}
func (c *claude) Append(ctx context.Context, t Turn, executed []Executed) error {
	var assistant, results []Object
	if t.Text != "" {
		assistant = append(assistant, Object{"type": "text", "text": t.Text})
	}
	for _, x := range t.Calls {
		assistant = append(assistant, Object{"type": "tool_use", "id": x.ID, "name": x.Name, "input": x.Arguments})
	}
	for _, x := range executed {
		b, err := json.Marshal(x.Result.Data)
		if err != nil {
			return err
		}
		var content any = string(b)
		if len(x.Result.Media) > 0 && x.Result.OK {
			parts := []Object{{"type": "text", "text": string(b)}}
			for _, m := range x.Result.Media {
				if err := m.validate(); err != nil {
					return err
				}
				var image Object
				if m.URL != "" && !strings.HasPrefix(m.URL, "data:") {
					image = Object{"type": "image", "source": Object{"type": "url", "url": m.URL}}
				} else {
					image, err = claudeImage(m.DataURL(), 7990)
					if err != nil {
						return err
					}
				}
				parts = append(parts, Object{"type": "text", "text": m.Name}, image)
			}
			content = parts
		}
		results = append(results, Object{"type": "tool_result", "tool_use_id": x.Call.ID, "content": content, "is_error": !x.Result.OK})
	}
	c.messages = append(c.messages, Object{"role": "assistant", "content": assistant}, Object{"role": "user", "content": results})
	return nil
}
