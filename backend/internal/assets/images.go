package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type Replicate struct {
	Key    string
	Client *http.Client
}

func (r Replicate) request(ctx context.Context, method, path string, payload any) (map[string]any, error) {
	var buf bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.replicate.com/v1"+path, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.Key)
	req.Header.Set("Content-Type", "application/json")
	var client http.Client
	if r.Client != nil {
		client = *r.Client
	} else {
		client.Timeout = 10 * time.Second
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP error occurred: HTTP %d", resp.StatusCode)
	}
	var body map[string]any
	err = json.NewDecoder(resp.Body).Decode(&body)
	return body, err
}
func (r Replicate) run(ctx context.Context, path string, payload map[string]any, kind string) (string, error) {
	res, err := r.request(ctx, "POST", path, payload)
	if err != nil {
		return "", err
	}
	id, _ := res["id"].(string)
	if id == "" {
		return "", errors.New("Prediction ID not found in initial response.")
	}
	for range 100 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		res, err = r.request(ctx, "GET", "/predictions/"+url.PathEscape(id), nil)
		if err != nil {
			return "", err
		}
		switch res["status"] {
		case "failed":
			return "", errors.New("Inference failed")
		case "error":
			msg, _ := res["error"].(string)
			if msg == "" {
				msg = "Unknown error"
			}
			return "", errors.New("Inference errored out: " + msg)
		case "succeeded":
			output := res["output"]
			if list, ok := output.([]any); ok && len(list) > 0 {
				output = list[0]
			}
			if obj, ok := output.(map[string]any); ok {
				output = obj["url"]
			}
			if u, ok := output.(string); ok && u != "" {
				return u, nil
			}
			return "", fmt.Errorf("Unexpected response from %s: %v", kind, res["output"])
		}
	}
	return "", errors.New("Inference timed out")
}
func (r Replicate) Generate(ctx context.Context, prompt, model string) (string, error) {
	path := "prunaai/z-image-turbo"
	input := map[string]any{"prompt": prompt, "width": 1024, "height": 1024, "go_fast": false, "output_format": "png", "guidance_scale": 0, "num_inference_steps": 8}
	if model == "flux_2_klein" {
		path = "black-forest-labs/flux-2-klein-4b"
		input = map[string]any{"prompt": prompt, "aspect_ratio": "1:1", "output_format": "png"}
	}
	return r.run(ctx, "/models/"+path+"/predictions", map[string]any{"input": input}, "Replicate image model prediction ("+model+")")
}
func (r Replicate) Remove(ctx context.Context, raw string) (string, error) {
	return r.run(ctx, "/predictions", map[string]any{"version": "a029dff38972b5fda4ec5d75d7d1cd25aeff621d2cf4946a41055d7db66b80bc", "input": map[string]any{"image": raw, "format": "png", "reverse": false, "threshold": 0, "background_type": "rgba"}}, "background remover")
}
func (r Replicate) Edit(ctx context.Context, prompt string, urls []string, aspect string) (string, error) {
	return r.run(ctx, "/models/prunaai/p-image-edit/predictions", map[string]any{"input": map[string]any{"prompt": prompt, "images": urls, "turbo": true, "aspect_ratio": aspect}}, "Replicate image edit model prediction")
}
