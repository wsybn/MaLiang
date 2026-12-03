package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"google.golang.org/genai"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
)

type gemini struct {
	s           Settings
	client      *genai.Client
	config      *genai.GenerateContentConfig
	contents    []*genai.Content
	mediaClient *http.Client
}

func newGemini(ctx context.Context, s Settings) (*gemini, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: s.Key, Backend: genai.BackendGeminiAPI, HTTPClient: s.HTTP})
	if err != nil {
		return nil, err
	}
	g := &gemini{s: s, client: client, mediaClient: assets.PublicClient(30 * time.Second)}
	temp := float32(1)
	tool := &genai.Tool{}
	for _, t := range s.Tools {
		tool.FunctionDeclarations = append(tool.FunctionDeclarations, &genai.FunctionDeclaration{Name: t.Name, Description: t.Description, ParametersJsonSchema: t.Parameters})
	}
	g.config = &genai.GenerateContentConfig{Temperature: &temp, MaxOutputTokens: 50000, SystemInstruction: &genai.Content{Parts: []*genai.Part{{Text: s.Messages[0].Text}}}, ThinkingConfig: &genai.ThinkingConfig{IncludeThoughts: true, ThinkingLevel: genai.ThinkingLevel(strings.ToUpper(s.Model.Effort))}, Tools: []*genai.Tool{tool}}
	for _, m := range s.Messages[1:] {
		content, err := geminiContent(m)
		if err != nil {
			return nil, err
		}
		g.contents = append(g.contents, content)
	}
	return g, nil
}
func geminiContent(m model.Message) (*genai.Content, error) {
	content := &genai.Content{Role: "user"}
	if m.Role == "assistant" {
		content.Role = "model"
	}
	text := m.Text
	for _, p := range m.Parts {
		if p.Type == "text" {
			text = p.Text
			break
		}
	}
	if text != "" {
		content.Parts = append(content.Parts, &genai.Part{Text: text})
	}
	for _, p := range m.Parts {
		if p.Image == nil {
			continue
		}
		raw := p.Image.URL
		if !strings.HasPrefix(raw, "data:") {
			content.Parts = append(content.Parts, &genai.Part{FileData: &genai.FileData{FileURI: raw}})
			continue
		}
		mime, b, err := splitDataURL(raw)
		if err != nil {
			return nil, err
		}
		if mime == "application/octet-stream" {
			mime = http.DetectContentType(b)
			if len(b) >= 8 && string(b[4:8]) == "ftyp" {
				mime = "video/mp4"
			}
			if !strings.HasPrefix(mime, "video/") && !strings.HasPrefix(mime, "image/") {
				continue
			}
		}
		part := &genai.Part{InlineData: &genai.Blob{MIMEType: mime, Data: b}, MediaResolution: &genai.PartMediaResolution{Level: genai.PartMediaResolutionLevelMediaResolutionUltraHigh}}
		if strings.HasPrefix(mime, "video/") {
			fps := 10.0
			part.VideoMetadata = &genai.VideoMetadata{FPS: &fps}
			part.MediaResolution.Level = genai.PartMediaResolutionLevelMediaResolutionHigh
		}
		content.Parts = append(content.Parts, part)
	}
	return content, nil
}
func (g *gemini) Stream(ctx context.Context, send func(Delta)) (Turn, error) {
	var t Turn
	native := &genai.Content{Role: "model"}
	if g.s.OnRequest != nil {
		report, err := g.report()
		if err != nil {
			return t, err
		}
		g.s.request(report)
	}
	for chunk, err := range g.client.Models.GenerateContentStream(ctx, g.s.Model.APIName, g.contents, g.config) {
		if err != nil {
			return t, err
		}
		if u := chunk.UsageMetadata; u != nil {
			t.Usage = &costs.Usage{Input: int64(u.PromptTokenCount - u.CachedContentTokenCount), Output: int64(u.CandidatesTokenCount + u.ThoughtsTokenCount), CacheRead: int64(u.CachedContentTokenCount), Total: int64(u.TotalTokenCount)}
		}
		if len(chunk.Candidates) == 0 || chunk.Candidates[0].Content == nil {
			continue
		}
		content := chunk.Candidates[0].Content
		if content.Role != "" {
			native.Role = content.Role
		}
		for _, p := range content.Parts {
			native.Parts = append(native.Parts, p)
			switch {
			case p.Thought && p.Text != "":
				send(Delta{Type: "thinking_delta", Text: p.Text})
			case p.FunctionCall != nil:
				f := p.FunctionCall
				id := f.ID
				if id == "" {
					id = NewID("tool-")
				}
				a := f.Args
				if a == nil {
					a = Object{}
				}
				t.Calls = append(t.Calls, Call{id, f.Name, a})
				send(Delta{Type: "tool_call_delta", ID: id, Name: f.Name, Arguments: a})
			case p.Text != "":
				t.Text += p.Text
				send(Delta{Type: "assistant_delta", Text: p.Text})
			}
		}
	}
	t.Native = native
	return t, nil
}
func (g *gemini) Append(ctx context.Context, t Turn, results []Executed) error {
	native, ok := t.Native.(*genai.Content)
	if !ok || len(native.Parts) == 0 {
		return errors.New("Gemini step is missing model content. Cannot append tool results without the original model turn.")
	}
	output := &genai.Content{Role: "user"}
	for _, x := range results {
		f := &genai.FunctionResponse{ID: x.Call.ID, Name: x.Call.Name, Response: x.Result.Data}
		for _, medium := range x.Result.Media {
			if err := medium.validate(); err != nil {
				return err
			}
			b, mime := medium.Bytes, medium.MIME
			if b == nil && medium.URL != "" {
				data, ct, err := assets.Download(ctx, g.mediaClient, medium.URL)
				if err != nil {
					continue
				}
				b = data
				if ct != "" {
					mime = strings.Split(ct, ";")[0]
				}
			}
			if b != nil {
				f.Parts = append(f.Parts, &genai.FunctionResponsePart{InlineData: &genai.FunctionResponseBlob{MIMEType: mime, Data: b, DisplayName: medium.Name}})
			}
		}
		output.Parts = append(output.Parts, &genai.Part{FunctionResponse: f})
	}
	g.contents = append(g.contents, native, output)
	return nil
}

// The report viewer consumes the original SDK's snake_case model dump. JSON
// schema property names and tool arguments belong to callers and stay verbatim.
func reportFields(v any) any {
	switch x := v.(type) {
	case []any:
		for i, item := range x {
			x[i] = reportFields(item)
		}
	case map[string]any:
		dst := Object{}
		for k, item := range x {
			var key strings.Builder
			for _, c := range k {
				if unicode.IsUpper(c) {
					key.WriteByte('_')
					c = unicode.ToLower(c)
				}
				key.WriteRune(c)
			}
			switch k {
			case "args", "response", "parametersJsonSchema":
			default:
				item = reportFields(item)
			}
			dst[key.String()] = item
		}
		return dst
	}
	return v
}
func (g *gemini) report() (Object, error) {
	data, err := json.Marshal(Object{"model": g.s.Model.APIName, "contents": g.contents, "config": g.config})
	if err != nil {
		return nil, err
	}
	var obj Object
	if err = json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	result := reportFields(obj).(Object)
	result["config"].(Object)["system_instruction"] = g.s.Messages[0].Text
	return result, nil
}
