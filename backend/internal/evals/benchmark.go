package evals

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"google.golang.org/genai"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/assets"
	"sort"
	"strings"
	"time"
)

//go:embed benchmarkdata
var benchmarkData embed.FS

type target struct {
	ID          string    `json:"target_id"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Image       *int      `json:"image_index"`
	Box         []float64 `json:"expected_box_2d"`
}

func benchmarkTargets() ([]target, error) {
	raw, e := benchmarkData.ReadFile("benchmarkdata/targets.json")
	if e != nil {
		return nil, e
	}
	var out []target
	e = json.Unmarshal(raw, &out)
	return out, e
}
func intersectionOverUnion(a, b []float64) float64 {
	if len(a) != 4 || len(b) != 4 {
		return 0
	}
	overlap := max(0, min(a[2], b[2])-max(a[0], b[0])) * max(0, min(a[3], b[3])-max(a[1], b[1]))
	union := (a[2]-a[0])*(a[3]-a[1]) + (b[2]-b[0])*(b[3]-b[1]) - overlap
	if union <= 0 {
		return 0
	}
	return overlap / union
}
func round(v float64, p int) float64 {
	scale := math.Pow10(p)
	return math.RoundToEven(v*scale) / scale
}
func legacyDetector(key string) assets.Detector {
	return func(ctx context.Context, sources []assets.SourceImage, queries []assets.AssetQuery) ([]assets.Detection, assets.BatchMetrics, error) {
		var m assets.BatchMetrics
		c, e := genai.NewClient(ctx, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{APIVersion: "v1alpha"}})
		if e != nil {
			return nil, m, e
		}
		raw, e := benchmarkData.ReadFile("benchmarkdata/legacy-prompt.txt")
		if e != nil {
			return nil, m, e
		}
		var labels []string
		var parts []*genai.Part
		for _, s := range sources {
			labels = append(labels, fmt.Sprintf("- image_index %d", s.Index))
			parts = append(parts, s.Part)
		}
		prompt := strings.NewReplacer("{{description}}", queries[0].Description, "{{sources}}", strings.Join(labels, "\n")).Replace(string(raw))
		parts = append(parts, &genai.Part{Text: prompt})
		temp := float32(0)
		start := time.Now()
		resp, e := c.Models.GenerateContent(ctx, "gemini-3.6-flash", []*genai.Content{{Role: "user", Parts: parts}}, &genai.GenerateContentConfig{Temperature: &temp, ResponseMIMEType: "application/json", ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelMinimal}})
		if e != nil {
			return nil, m, e
		}
		m.Seconds = time.Since(start).Seconds()
		m.ResponseID = resp.ResponseID
		if u := resp.UsageMetadata; u != nil {
			m.Input = u.PromptTokenCount
			m.Output = u.CandidatesTokenCount
			m.Thoughts = u.ThoughtsTokenCount
			m.Total = u.TotalTokenCount
		}
		text := resp.Text()
		i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
		if i < 0 || j < i {
			return nil, m, nil
		}
		var d assets.Detection
		if json.Unmarshal([]byte(text[i:j+1]), &d) != nil {
			return nil, m, nil
		}
		d.ID = queries[0].ID
		return []assets.Detection{d}, m, nil
	}
}
func boxOverlay(img *image.RGBA, box []float64, label string, expected bool) {
	if len(box) != 4 {
		return
	}
	w, h := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	x := func(v float64) int { return int(math.RoundToEven(v * w / 1000)) }
	y := func(v float64) int { return int(math.RoundToEven(v * h / 1000)) }
	r := image.Rect(x(box[1]), y(box[0]), x(box[3])+1, y(box[2])+1)
	c := color.RGBA{227, 75, 75, 255}
	stroke := 3
	ty := max(12, r.Min.Y-6)
	if expected {
		c = color.RGBA{22, 163, 106, 255}
		stroke = 4
		ty = r.Min.Y + 15
	}
	fill := image.NewUniform(c)
	for _, edge := range []image.Rectangle{image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+stroke), image.Rect(r.Min.X, r.Max.Y-stroke, r.Max.X, r.Max.Y), image.Rect(r.Min.X, r.Min.Y, r.Min.X+stroke, r.Max.Y), image.Rect(r.Max.X-stroke, r.Min.Y, r.Max.X, r.Max.Y)} {
		draw.Draw(img, edge, fill, image.Point{}, draw.Src)
	}
	pen := font.Drawer{Dst: img, Src: fill, Face: basicfont.Face7x13, Dot: fixed.P(r.Min.X+3, ty)}
	pen.DrawString(label)
}
func score(name, dir string, threshold, seconds float64, targets []target, sources []assets.SourceImage, result assets.Extracted) (Object, error) {
	overlays := map[int]*image.RGBA{}
	for _, s := range sources {
		im := image.NewRGBA(s.Pixels.Bounds())
		draw.Draw(im, im.Bounds(), s.Pixels, s.Pixels.Bounds().Min, draw.Src)
		overlays[s.Index] = im
	}
	count, present := 0, 0
	sum := 0.
	rows := []Object{}
	for i, t := range targets {
		r := assets.Extraction{Status: "missing"}
		if i < len(result.Assets) {
			r = result.Assets[i]
		}
		match := (t.Image == nil && r.Index == nil) || (t.Image != nil && r.Index != nil && *t.Image == *r.Index)
		ok := r.Status == "missing" && r.Box == nil
		var iou any
		if t.Box != nil {
			v := 0.
			if match {
				v = intersectionOverUnion(t.Box, r.Box)
			}
			iou = round(v, 4)
			sum += v
			present++
			ok = r.Status == "ok" && match && v >= threshold
		}
		if ok {
			count++
		}
		var crop any
		if len(r.PNG) > 0 {
			f := "crops/" + name + "_" + t.ID + ".png"
			if e := os.WriteFile(filepath.Join(dir, f), r.PNG, 0644); e != nil {
				return nil, e
			}
			crop = f
		}
		if t.Image != nil && overlays[*t.Image] != nil {
			boxOverlay(overlays[*t.Image], t.Box, "E "+t.ID, true)
		}
		if r.Index != nil && overlays[*r.Index] != nil {
			boxOverlay(overlays[*r.Index], r.Box, "P "+t.ID, false)
		}
		rows = append(rows, Object{"target_id": t.ID, "category": t.Category, "description": t.Description, "expected_image_index": t.Image, "predicted_image_index": r.Index, "expected_box_2d": t.Box, "predicted_box_2d": r.Box, "status": r.Status, "source_match": match, "box_iou": iou, "success": ok, "crop_file": crop})
	}
	for i, img := range overlays {
		f, e := os.Create(filepath.Join(dir, fmt.Sprintf("%s_source_%d_overlay.png", name, i)))
		if e != nil {
			return nil, e
		}
		e = png.Encode(f, img)
		ce := f.Close()
		if e != nil {
			return nil, e
		}
		if ce != nil {
			return nil, ce
		}
	}
	var tokens assets.BatchMetrics
	for _, m := range result.Metrics {
		tokens.Input += m.Input
		tokens.Output += m.Output
		tokens.Thoughts += m.Thoughts
		tokens.Total += m.Total
	}
	settings := Object{"batch_size": 25, "response_schema": true, "temperature": 0.5, "thinking": "minimal", "media_resolution": "ULTRA_HIGH (2240 image tokens/image)"}
	if name == "old_ultra_high" {
		settings["batch_size"] = 1
		settings["response_schema"] = false
		settings["temperature"] = 0
	}
	if name == "new_high" {
		settings["media_resolution"] = "HIGH (1120 image tokens/image)"
	}
	return Object{"name": name, "settings": settings, "latency_seconds": round(seconds, 3), "request_count": len(result.Metrics), "token_usage": Object{"prompt": tokens.Input, "candidate": tokens.Output, "thoughts": tokens.Thoughts, "total": tokens.Total}, "success_count": count, "target_count": len(targets), "success_rate": round(float64(count)/float64(len(targets)), 4), "mean_present_box_iou": round(sum/float64(present), 4), "targets": rows}, nil
}
func Benchmark(ctx context.Context, key, dir string, threshold float64) error {
	return benchmark(ctx, dir, threshold, legacyDetector(key), assets.GeminiDetector(key, nil))
}
func benchmark(ctx context.Context, dir string, threshold float64, legacy, batch assets.Detector) error {
	targets, e := benchmarkTargets()
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Join(dir, "crops"), 0755); e != nil {
		return e
	}
	var urls, descriptions, categories []string
	seen := map[string]bool{}
	for i := 1; i <= 2; i++ {
		name := fmt.Sprintf("fixture_source_%d.png", i)
		b, e := benchmarkData.ReadFile("benchmarkdata/" + name)
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0644); e != nil {
			return e
		}
		urls = append(urls, assets.DataURL(b, "image/png"))
	}
	for _, t := range targets {
		descriptions = append(descriptions, t.Description)
		if !seen[t.Category] {
			categories = append(categories, t.Category)
			seen[t.Category] = true
		}
	}
	sort.Strings(categories)
	var profiles []Object
	for _, name := range []string{"old_ultra_high", "new_high", "new_ultra_high"} {
		resolution := genai.PartMediaResolutionLevelMediaResolutionUltraHigh
		if name == "new_high" {
			resolution = genai.PartMediaResolutionLevelMediaResolutionHigh
		}
		sources := assets.Sources(ctx, urls, resolution)
		fmt.Printf("running %s...\n", name)
		start := time.Now()
		var result assets.Extracted
		if name == "old_ultra_high" {
			detect := legacy
			for _, desc := range descriptions {
				one, e := assets.Extract(ctx, sources, []string{desc}, detect)
				if e != nil {
					return e
				}
				result.Assets = append(result.Assets, one.Assets...)
				result.Metrics = append(result.Metrics, one.Metrics...)
			}
		} else {
			result, e = assets.Extract(ctx, sources, descriptions, batch)
			if e != nil {
				return e
			}
		}
		profile, e := score(name, dir, threshold, time.Since(start).Seconds(), targets, sources, result)
		if e != nil {
			return e
		}
		profiles = append(profiles, profile)
	}
	manifest := Object{"generated_at": time.Now().UTC().Format(time.RFC3339Nano), "model": "gemini-3.6-flash", "iou_threshold": threshold, "fixture": Object{"source_count": len(urls), "target_count": len(targets), "categories": categories}, "profiles": profiles}
	b, e := json.MarshalIndent(manifest, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0644); e != nil {
		return e
	}
	render, e := template.New("report.html.tmpl").Funcs(template.FuncMap{"json": func(v any) string { b, _ := json.Marshal(v); return string(b) }, "metric": func(v any) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprintf("%.3f", v)
	}}).ParseFS(benchmarkData, "benchmarkdata/report.html.tmpl")
	if e != nil {
		return e
	}
	var doc bytes.Buffer
	if e = render.Execute(&doc, manifest); e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(dir, "report.html"), doc.Bytes(), 0644); e != nil {
		return e
	}
	fmt.Println("profile\tsuccess\tmean_iou\tlatency_s\trequests\ttotal_tokens")
	for _, p := range profiles {
		fmt.Printf("%s\t%d/%d\t%v\t%v\t%v\t%v\n", p["name"], p["success_count"], p["target_count"], p["mean_present_box_iou"], p["latency_seconds"], p["request_count"], p["token_usage"].(Object)["total"])
	}
	fmt.Printf("manifest=%s\nreport=%s\n", filepath.Join(dir, "manifest.json"), filepath.Join(dir, "report.html"))
	return nil
}
