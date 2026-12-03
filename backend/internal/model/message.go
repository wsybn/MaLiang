package model

import (
	_ "embed"
	"encoding/json"
)

type Image struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}
type Part struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Image *Image `json:"image_url,omitempty"`
}
type Message struct {
	Role  string
	Text  string
	Parts []Part
}

func (m Message) MarshalJSON() ([]byte, error) {
	var content any = m.Text
	if m.Parts != nil {
		parts := make([]map[string]any, 0, len(m.Parts))
		for _, p := range m.Parts {
			if p.Type == "text" {
				parts = append(parts, map[string]any{"type": "text", "text": p.Text})
			} else {
				parts = append(parts, map[string]any{"type": p.Type, "image_url": p.Image})
			}
		}
		content = parts
	}
	return json.Marshal(map[string]any{"role": m.Role, "content": content})
}
func UserMedia(text string, urls []string) Message {
	p := make([]Part, 0, len(urls)+1)
	for _, u := range urls {
		p = append(p, Part{Type: "image_url", Image: &Image{URL: u, Detail: "high"}})
	}
	p = append(p, Part{Type: "text", Text: text})
	return Message{Role: "user", Parts: p}
}

type Tool struct {
	Name             string         `json:"name"`
	Description      string         `json:"description"`
	Parameters       map[string]any `json:"parameters"`
	StrictParameters map[string]any `json:"openai_parameters"`
}

//go:embed tools.json
var toolJSON []byte

func Tools(generate, edit, extract, preview bool) []Tool {
	var all []Tool
	if err := json.Unmarshal(toolJSON, &all); err != nil {
		panic(err)
	}
	out := make([]Tool, 0, len(all))
	for _, t := range all {
		if (t.Name == "generate_images" && !generate) || (t.Name == "edit_images" && !edit) || (t.Name == "extract_assets" && !extract) || (t.Name == "screenshot_preview" && !preview) {
			continue
		}
		out = append(out, t)
	}
	return out
}
