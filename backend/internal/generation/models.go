package generation

import (
	"errors"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
)

const MissingKeys = "No OpenAI, Anthropic, or Gemini API key found. Please add the environment variable OPENAI_API_KEY, ANTHROPIC_API_KEY, or GEMINI_API_KEY to backend/.env or in the settings dialog. If you add it to .env, make sure to restart the backend server."

func CreateDefaults(kind string) []string {
	if kind == "text" {
		return append([]string(nil), allKeysModelsTextCreate...)
	}
	return append([]string(nil), allKeysModelsDefault...)
}

func (q Request) Count() int {
	if q.Mode == "video" || q.Operation == "update" {
		return 2
	}
	return 4
}
func Select(q Request, c config.Config) ([]string, error) {
	o, a, g := q.OpenAIKey != "", q.AnthropicKey != "", q.GeminiKey != ""
	var list []string
	switch {
	case q.Mode == "video":
		if !g {
			return nil, errors.New(MissingKeys)
		}
		list = videoVariantModels
	case o && a && g:
		switch {
		case q.Operation == "update":
			list = allKeysModelsUpdate
		case q.Mode == "text":
			list = allKeysModelsTextCreate
		default:
			list = allKeysModelsDefault
		}
	case a && g:
		list = geminiAnthropicModels
	case o && g:
		list = geminiOpenaiModels
	case o && a:
		list = openaiAnthropicModels
	case o:
		list = openaiOnlyModels
	case a:
		list = anthropicOnlyModels
	case g:
		list = geminiOnlyModels
	default:
		return nil, errors.New(MissingKeys)
	}
	result := make([]string, q.Count())
	deepseek := c.IsDeepSeek(q.OpenAIBase)
	for i := range result {
		name := list[i%len(list)]
		m, _ := model.Lookup(name)
		if deepseek && m.Provider == "openai" {
			name = "deepseek-flash"
		}
		result[i] = name
	}
	return result, nil
}
