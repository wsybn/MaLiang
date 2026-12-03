package generation

import (
	"context"
	"errors"
	"fmt"
	ai "github.com/openai/openai-go/v3"
	"screenshot-to-code/backend/internal/agent"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/preview"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Service struct {
	DB      *storage.Database
	Browser preview.Renderer
}

func ID() string { return providers.NewID("gen_" + time.Now().Format("20060102_150405") + "_") }
func stillImages(messages []model.Message) []string {
	var images []string
	for _, msg := range messages {
		for _, p := range msg.Parts {
			if p.Image != nil && strings.HasPrefix(p.Image.URL, "data:image/") && strings.Contains(p.Image.URL, ",") {
				images = append(images, p.Image.URL)
			}
		}
	}
	return images
}

func (s Service) Variant(ctx context.Context, q Request, messages []model.Message, name string, store assets.Store, info storage.RunInfo, send func(agent.Event)) (string, error) {
	m, ok := model.Lookup(name)
	if !ok {
		return "", fmt.Errorf("Unsupported model: %s", name)
	}
	images := stillImages(messages)
	tools := model.Tools(q.GenerateImages, q.ReplicateKey != "", q.ExtractAssets && len(images) > 0 && q.GeminiKey != "", s.Browser != nil && s.Browser.Available())
	key := q.OpenAIKey
	switch m.Provider {
	case "anthropic":
		key = q.AnthropicKey
	case "gemini":
		key = q.GeminiKey
	}
	if key == "" {
		provider := map[string]string{"openai": "OpenAI", "anthropic": "Anthropic", "gemini": "Gemini"}[m.Provider]
		if info.Entry == "eval" {
			return "", fmt.Errorf("%s API key not found", provider)
		}
		return "", fmt.Errorf("%s API key is missing.", provider)
	}
	info.AssetBaseURL = store.BaseURL
	rec := s.DB.Start(info, m, messages)
	var recordRequest func(any)
	if rec != nil {
		recordRequest = rec.Request
	}
	session, err := providers.New(ctx, providers.Settings{Model: m, Messages: messages, Key: key, BaseURL: q.OpenAIBase, Tools: tools, OnRequest: recordRequest})
	if err != nil {
		rec.End(ctx, "", err)
		return "", err
	}
	box := &agent.Toolbox{File: agent.File{Path: q.File.Path, Content: q.File.Content}, GenerateImages: q.GenerateImages, Options: q.Options, Images: images, Store: store, Replicate: assets.Replicate{Key: q.ReplicateKey}, GeminiKey: q.GeminiKey, Preview: s.Browser}
	engine := agent.Engine{Tools: box, Model: m, Recorder: rec, Send: send, Variant: info.Variant}
	engine.Seed(messages)
	return engine.Run(ctx, session)
}
func variantError(err error, prod bool) string {
	if errors.Is(err, providers.ErrOpenAIReadTimeout) {
		return ""
	}
	var api *ai.Error
	if !errors.As(err, &api) {
		return err.Error()
	}
	var msg string
	switch api.StatusCode {
	case 401:
		msg = "Incorrect OpenAI key. Please make sure your OpenAI API key is correct, or create a new OpenAI API key on your OpenAI dashboard."
	case 404:
		msg = api.Message + ". Please make sure you have followed the instructions correctly to obtain an OpenAI key with GPT vision access: https://github.com/abi/screenshot-to-code/blob/main/Troubleshooting.md"
	case 429:
		msg = "OpenAI error - 'You exceeded your current quota, please check your plan and billing details.'"
	default:
		return err.Error()
	}
	if prod {
		msg += " Alternatively, you can purchase code generation credits directly on this website."
	}
	return msg
}
func (s Service) Generate(ctx context.Context, params map[string]any, base string, send func(agent.Event)) error {
	cfg := s.DB.Config
	q, err := Parse(params, cfg)
	if err != nil {
		return err
	}
	store := assets.NewStore(cfg.Assets, base)
	if err := q.AttachUploadedIDs(store); err != nil {
		return err
	}
	send(agent.Event{Type: "variantCount", Value: strconv.Itoa(q.Count())})
	for i := range q.Count() {
		send(agent.Event{Type: "status", Variant: i, Value: "Generating code..."})
	}
	messages, err := BuildPrompt(q)
	if err != nil {
		return errors.New("Error assembling prompt. Contact support at support@getwhimsyworks.com")
	}
	fmt.Println(frame("PROMPT PREVIEW", PromptPreview(messages, 280), 120))
	models, err := Select(q, cfg)
	if err != nil {
		return err
	}
	if cfg.Debug {
		send(agent.Event{Type: "variantModels", Data: map[string]any{"models": models}})
	}
	generation := ID()
	var group sync.WaitGroup
	var successes atomic.Int32
	for i, name := range models {
		group.Go(func() {
			info := storage.RunInfo{Generation: generation, Variant: i, Entry: "websocket", Stack: q.Stack, Mode: q.Mode, Operation: q.Operation}
			out, err := s.Variant(ctx, q, messages, name, store, info, send)
			if err != nil {
				if ctx.Err() == nil {
					send(agent.Event{Type: "variantError", Variant: i, Value: variantError(err, cfg.Production)})
				}
				return
			}
			successes.Add(1)
			if out != "" {
				send(agent.Event{Type: "setCode", Variant: i, Value: out})
			}
			send(agent.Event{Type: "variantComplete", Variant: i, Value: "Variant generation complete"})
		})
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if successes.Load() == 0 {
		return errors.New("Error generating code. Please contact support.")
	}
	return nil
}
