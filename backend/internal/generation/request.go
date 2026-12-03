package generation

import (
	"fmt"
	"slices"
	"strings"

	"screenshot-to-code/backend/internal/config"
)

var Stacks = []string{"html_css", "html_tailwind", "react_tailwind", "bootstrap", "ionic_tailwind", "vue_tailwind"}

type Turn struct {
	Role, Text, FullText string
	Images, Videos       []string
}
type File struct{ Path, Content string }
type Request struct {
	Stack, Mode, Operation, Design                               string
	Prompt                                                       Turn
	History                                                      []Turn
	File                                                         File
	Options                                                      []string
	GenerateImages, ExtractAssets                                bool
	OpenAIKey, AnthropicKey, GeminiKey, ReplicateKey, OpenAIBase string
}

func stringValue(value any) string { s, _ := value.(string); return s }
func stringList(value any) []string {
	var dst []string
	if vals, ok := value.([]any); ok {
		for _, v := range vals {
			if s, ok := v.(string); ok {
				dst = append(dst, s)
			}
		}
	}
	return dst
}
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}
func flagValue(m map[string]any, k string) bool { v, ok := m[k]; return !ok || truthy(v) }
func parseTurn(value any) Turn {
	m, _ := value.(map[string]any)
	return Turn{Role: stringValue(m["role"]), Text: stringValue(m["text"]), FullText: stringValue(m["fullText"]), Images: stringList(m["images"]), Videos: stringList(m["videos"])}
}
func Parse(params map[string]any, c config.Config) (Request, error) {
	q := Request{Stack: stringValue(params["generatedCodeConfig"]), Mode: stringValue(params["inputMode"]), Operation: "create", GenerateImages: flagValue(params, "isImageGenerationEnabled"), ExtractAssets: flagValue(params, "isAssetExtractionEnabled"), Design: strings.TrimSpace(stringValue(params["designSystem"]))}
	if !slices.Contains(Stacks, q.Stack) {
		return q, fmt.Errorf("Invalid generated code config: %s", q.Stack)
	}
	if !slices.Contains([]string{"image", "video", "text"}, q.Mode) {
		return q, fmt.Errorf("Invalid input mode: %v", pythonValue(params["inputMode"]))
	}
	if v, ok := params["generationType"]; ok {
		q.Operation = stringValue(v)
		if q.Operation != "create" && q.Operation != "update" {
			return q, fmt.Errorf("Invalid generation type: %v", pythonValue(v))
		}
	}
	var err error
	requestURL := stringValue(params["openAiBaseURL"])
	if c.Production {
		requestURL = ""
	}
	q.OpenAIKey, q.OpenAIBase, err = c.OpenAICredentials(stringValue(params["openAiApiKey"]), requestURL)
	if err != nil {
		return q, err
	}
	key := func(field, env string) string {
		if value := stringValue(params[field]); value != "" {
			return value
		}
		return env
	}
	q.AnthropicKey = key("anthropicApiKey", c.AnthropicKey)
	q.GeminiKey = key("geminiApiKey", c.GeminiKey)
	q.ReplicateKey = key("replicateApiKey", c.ReplicateKey)
	q.Prompt = parseTurn(params["prompt"])
	if history, ok := params["history"].([]any); ok {
		for _, v := range history {
			t := parseTurn(v)
			if t.Role == "assistant" || t.Role == "user" {
				q.History = append(q.History, t)
			}
		}
	}
	if f, ok := params["fileState"].(map[string]any); ok {
		if content := stringValue(f["content"]); strings.TrimSpace(content) != "" {
			path := stringValue(f["path"])
			if path == "" {
				path = "index.html"
			}
			q.File = File{path, content}
		}
	}
	if opts, ok := params["optionCodes"].([]any); ok {
		for _, v := range opts {
			if v == nil {
				q.Options = append(q.Options, "")
			} else {
				q.Options = append(q.Options, pythonValue(v))
			}
		}
	}
	return q, nil
}
func pythonValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	default:
		return fmt.Sprint(x)
	}
}
