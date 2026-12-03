package agent

import (
	"context"
	"fmt"
	"google.golang.org/genai"
	"maps"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/providers"
	"slices"
	"strings"
	"sync"
)

func batchImages(n int, work func(int)) {
	for start := 0; start < n; start += 20 {
		var wg sync.WaitGroup
		for i := start; i < min(start+20, n); i++ {
			wg.Go(func() { work(i) })
		}
		wg.Wait()
	}
}
func (t *Toolbox) imageTools(ctx context.Context, c providers.Call) Result {
	if c.Name == "edit_images" {
		return t.editImages(ctx, c.Arguments)
	}
	gen := c.Name == "generate_images"
	field, mI, mN := "image_urls", "Missing image_urls", "No valid image_urls"
	if gen {
		if !t.GenerateImages {
			return failed("Image generation is disabled.", "Image generation disabled")
		}
		field, mI, mN = "prompts", "Missing prompts", "No valid prompts"
	} else if t.Replicate.Key == "" {
		return failed("Background removal requires REPLICATE_API_KEY.", "Missing Replicate API key")
	}
	raw, _ := c.Arguments[field].([]any)
	if len(raw) == 0 {
		return failed(c.Name+" requires a non-empty "+field+" list", mI)
	}
	items := cleaned(raw, true)
	if len(items) == 0 {
		msg := "No valid image URLs provided"
		if gen {
			msg = "No valid prompts provided"
		}
		return failed(msg, mN)
	}
	if gen && t.Replicate.Key == "" {
		return failed("No API key available for image generation.", "Missing image generation API key")
	}
	urls := make([]string, len(items))
	batchImages(len(items), func(i int) {
		if gen {
			urls[i], _ = t.Replicate.Generate(ctx, items[i], "z_image_turbo")
		} else {
			urls[i], _ = t.Replicate.Remove(ctx, t.Store.Inline(items[i]))
		}
	})
	var media []providers.Media
	summary := []Object{}
	rows := []Object{}
	byPrompt := Object{}
	for i, item := range items {
		var resultURL any
		status := "error"
		if urls[i] != "" {
			resultURL = urls[i]
			status = "ok"
			prefix := "no_bg_"
			if gen {
				prefix = "generated_"
			}
			media = append(media, providers.Media{Name: fmt.Sprintf("%s%d.png", prefix, i), MIME: assets.GuessMIME(urls[i]), URL: urls[i]})
		}
		if gen {
			byPrompt[item] = resultURL
			summary = append(summary, Object{"prompt": item, "url": resultURL, "status": status})
		} else {
			rows = append(rows, Object{"image_url": item, "result_url": resultURL, "status": status})
			summary = append(summary, Object{"image_url": shortened(item, 100), "result_url": resultURL, "status": status})
		}
	}
	var images any = rows
	if gen {
		images = byPrompt
	}
	return Result{OK: true, Data: Object{"images": images}, Summary: Object{"images": summary}, Media: media}
}
func (t *Toolbox) editImages(ctx context.Context, a Object) Result {
	if t.Replicate.Key == "" {
		return failed("Image editing requires REPLICATE_API_KEY.", "Missing Replicate API key")
	}
	edits, _ := a["edits"].([]any)
	if len(edits) == 0 {
		return failed("edit_images requires a non-empty edits list", "Missing edits")
	}
	rows := make([]Object, len(edits))
	batchImages(len(edits), func(i int) {
		args, valid := edits[i].(Object)
		prompt := strings.TrimSpace(text(args["prompt"]))
		urls := cleaned(args["image_urls"], false)
		if urls == nil {
			urls = []string{}
		}
		aspect := text(args["aspect_ratio"])
		if !slices.Contains([]string{"match_input_image", "1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}, aspect) {
			aspect = "match_input_image"
		}
		row := Object{"prompt": prompt, "image_urls": urls, "result_url": nil, "status": "error", "aspect_ratio": aspect}
		rows[i] = row
		if !valid {
			row["error"] = fmt.Sprintf("Edit %d must be an object.", i+1)
			return
		}
		var msgs []string
		if prompt == "" {
			msgs = append(msgs, "prompt must be non-empty")
		}
		if len(urls) == 0 {
			msgs = append(msgs, "image_urls must contain at least one valid URL")
		}
		if len(msgs) > 0 {
			row["error"] = strings.Join(msgs, "; ")
			return
		}
		inputs := make([]string, len(urls))
		for j, raw := range urls {
			inputs[j] = t.Store.Inline(raw)
		}
		output, err := t.Replicate.Edit(ctx, prompt, inputs, aspect)
		if err != nil {
			row["error"] = err.Error()
			return
		}
		row["result_url"] = output
		row["status"] = "ok"
	})
	var media []providers.Media
	for i, row := range rows {
		if raw, ok := row["result_url"].(string); ok {
			media = append(media, providers.Media{Name: fmt.Sprintf("edited_%d.png", i), MIME: assets.GuessMIME(raw), URL: raw})
		}
	}
	return Result{OK: true, Data: Object{"images": rows}, Summary: Object{"images": rows}, Media: media}
}
func (t *Toolbox) extract(ctx context.Context, a Object) Result {
	if t.GeminiKey == "" {
		return failed("Asset extraction requires GEMINI_API_KEY.", "Missing Gemini API key")
	}
	if len(t.Images) == 0 {
		return failed("No input images are available for asset extraction.", "No input images")
	}
	raw, _ := a["asset_descriptions"].([]any)
	if len(raw) == 0 {
		raw, _ = a["descriptions"].([]any)
	}
	if len(raw) == 0 {
		return failed("extract_assets requires a non-empty asset_descriptions list", "Missing asset_descriptions")
	}
	descriptions := cleaned(raw, false)
	if len(descriptions) == 0 {
		return failed("No valid asset descriptions provided", "No valid asset_descriptions")
	}
	source := assets.Sources(ctx, t.Images, genai.PartMediaResolutionLevelMediaResolutionUltraHigh)
	detect := t.Detect
	if detect == nil {
		detect = assets.GeminiDetector(t.GeminiKey, nil)
	}
	result, err := assets.Extract(ctx, source, descriptions, detect)
	if err != nil {
		return failed("Asset extraction failed: "+err.Error(), "Asset extraction failed")
	}
	rows, summary := []Object{}, []Object{}
	var unresolved []Object
	var media []providers.Media
	for i, item := range result.Assets {
		row := Object{"description": item.Description, "public_url": nil, "content_type": nil, "status": item.Status, "image_part_index": nil, "image_display_name": nil, "box_2d": item.Box, "image_index": item.Index, "label": item.Label}
		if len(item.PNG) > 0 {
			part := providers.Media{Name: fmt.Sprintf("asset_%d.png", i), MIME: "image/png", Bytes: item.PNG}
			row["image_part_index"] = len(media)
			row["image_display_name"] = part.Name
			media = append(media, part)
			if saved, err := t.Store.Save(item.PNG, "image/png"); err == nil {
				row["public_url"] = saved.URL
				row["content_type"] = saved.MIME
				row["status"] = "ok"
			} else {
				row["status"] = "error"
			}
		}
		if row["status"] != "ok" {
			unresolved = append(unresolved, Object{"description": item.Description, "status": row["status"]})
		}
		rows = append(rows, row)
		s := maps.Clone(row)
		s["public_url"] = text(s["public_url"])
		s["content_type"] = text(s["content_type"])
		s["description"] = shortened(item.Description, 120)
		label := ""
		if item.Label != nil {
			label = *item.Label
		}
		s["label"] = label
		summary = append(summary, s)
	}
	ok := len(rows) > len(unresolved)
	data := Object{"assets": rows}
	if len(unresolved) > 0 {
		data["unresolved_assets"] = unresolved
	}
	if !ok {
		msg := result.Error
		if msg == "" {
			msg = "No assets could be extracted from the input images."
		}
		data["error"] = msg
	}
	return Result{OK: ok, Data: data, Summary: Object{"assets": summary, "unresolved_count": len(unresolved), "error": data["error"]}, Media: media}
}
