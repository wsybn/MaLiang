package assets

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"
	"google.golang.org/genai"
	"image"
	"image/png"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed detection-prompt.txt
var detectionPrompt string

//go:embed detection-system.txt
var detectionSystem string

//go:embed detection-schema.json
var detectionSchema []byte

type Detection struct {
	ID    string    `json:"request_id"`
	Image *int      `json:"image_index"`
	Box   []float64 `json:"box_2d"`
	Label *string   `json:"label"`
}
type Extraction struct {
	Description string
	Index       *int
	Box         []float64
	Label       *string
	Status      string
	PNG         []byte
}
type SourceImage struct {
	Index  int
	Pixels image.Image
	Part   *genai.Part
}
type AssetQuery struct {
	ID          string `json:"request_id"`
	Description string `json:"description"`
}
type BatchMetrics struct {
	Input, Output, Thoughts, Total int32
	Seconds                        float64
	ResponseID                     string
}
type Detector func(context.Context, []SourceImage, []AssetQuery) ([]Detection, BatchMetrics, error)
type Extracted struct {
	Assets  []Extraction
	Error   string
	Metrics []BatchMetrics
}

func decodeSource(ctx context.Context, b []byte, mime string) (image.Image, error) {
	if mime == "image/heic" || mime == "image/heif" {
		dir, err := os.MkdirTemp("", "stc-heif-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		input := filepath.Join(dir, "input.heif")
		out := filepath.Join(dir, "output.png")
		if err = os.WriteFile(input, b, 0600); err != nil {
			return nil, err
		}
		binary, err := exec.LookPath("heif-dec")
		if err != nil {
			binary, err = exec.LookPath("heif-convert")
		}
		if err != nil {
			return nil, err
		}
		if err = exec.CommandContext(ctx, binary, input, out).Run(); err != nil {
			return nil, err
		}
		if _, err = os.Stat(out); os.IsNotExist(err) {
			out = filepath.Join(dir, "output-1.png")
		}
		b, err = os.ReadFile(out)
		if err != nil {
			return nil, err
		}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > 90000000 {
		return nil, fmt.Errorf("image exceeds pixel limit")
	}
	return imaging.Decode(bytes.NewReader(b), imaging.AutoOrientation(true))
}
func Sources(ctx context.Context, urls []string, resolution genai.PartMediaResolutionLevel) []SourceImage {
	var sources []SourceImage
	for i, raw := range urls {
		b, mime, err := ImageData(raw)
		if err != nil {
			continue
		}
		switch mime {
		case "image/png", "image/jpeg", "image/webp", "image/heif", "image/heic":
		default:
			continue
		}
		pixels, err := decodeSource(ctx, b, mime)
		if err != nil {
			continue
		}
		var encoded bytes.Buffer
		if png.Encode(&encoded, pixels) != nil {
			continue
		}
		part := &genai.Part{InlineData: &genai.Blob{MIMEType: "image/png", Data: encoded.Bytes()}, MediaResolution: &genai.PartMediaResolution{Level: resolution}}
		sources = append(sources, SourceImage{i + 1, pixels, part})
	}
	return sources
}
func GeminiDetector(key string, httpClient *http.Client) Detector {
	return func(ctx context.Context, sources []SourceImage, items []AssetQuery) ([]Detection, BatchMetrics, error) {
		client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI, HTTPClient: httpClient, HTTPOptions: genai.HTTPOptions{APIVersion: "v1alpha"}})
		if err != nil {
			return nil, BatchMetrics{}, err
		}
		var mapping []string
		parts := make([]*genai.Part, 0, len(sources)+1)
		for i, s := range sources {
			bounds := s.Pixels.Bounds()
			mapping = append(mapping, fmt.Sprintf("- attached image %d = source image %d (%dx%d pixels after EXIF normalization)", i+1, s.Index, bounds.Dx(), bounds.Dy()))
			parts = append(parts, s.Part)
		}
		var raw bytes.Buffer
		enc := json.NewEncoder(&raw)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err = enc.Encode(items); err != nil {
			return nil, BatchMetrics{}, err
		}
		prompt := strings.NewReplacer("{{source_mapping}}", strings.Join(mapping, "\n"), "{{request_json}}", strings.TrimSuffix(raw.String(), "\n")).Replace(detectionPrompt)
		parts = append(parts, &genai.Part{Text: prompt})
		var schema map[string]any
		if err = json.Unmarshal(detectionSchema, &schema); err != nil {
			return nil, BatchMetrics{}, err
		}
		temp := float32(.5)
		cfg := &genai.GenerateContentConfig{Temperature: &temp, SystemInstruction: &genai.Content{Parts: []*genai.Part{{Text: detectionSystem}}}, ResponseMIMEType: "application/json", ResponseJsonSchema: schema, ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelMinimal}}
		start := time.Now()
		resp, err := client.Models.GenerateContent(ctx, "gemini-3.6-flash", []*genai.Content{{Role: "user", Parts: parts}}, cfg)
		m := BatchMetrics{Seconds: time.Since(start).Seconds()}
		if err != nil {
			return nil, m, err
		}
		m.ResponseID = resp.ResponseID
		if u := resp.UsageMetadata; u != nil {
			m.Input = u.PromptTokenCount
			m.Output = u.CandidatesTokenCount
			m.Thoughts = u.ThoughtsTokenCount
			m.Total = u.TotalTokenCount
		}
		var parsed struct {
			Detections []Detection `json:"detections"`
		}
		if json.Unmarshal([]byte(resp.Text()), &parsed) != nil {
			return nil, m, nil
		}
		return parsed.Detections, m, nil
	}
}
func normalizeBox(box []float64) []float64 {
	if len(box) != 4 {
		return nil
	}
	for _, x := range box {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
	}
	low := func(x, y float64) float64 { return max(0, min(1000, min(x, y))) }
	high := func(x, y float64) float64 { return max(0, min(1000, max(x, y))) }
	b := []float64{low(box[0], box[2]), low(box[1], box[3]), high(box[0], box[2]), high(box[1], box[3])}
	if b[0] >= b[2] || b[1] >= b[3] {
		return nil
	}
	return b
}
func Extract(ctx context.Context, sources []SourceImage, descriptions []string, detect Detector) (Extracted, error) {
	out := Extracted{Assets: []Extraction{}}
	if len(sources) == 0 {
		out.Error = "No valid input images were available for asset extraction."
		return out, nil
	}
	queries := make([]AssetQuery, len(descriptions))
	for i, d := range descriptions {
		queries[i] = AssetQuery{fmt.Sprintf("asset-%04d", i+1), d}
	}
	type batch struct {
		detections []Detection
		metrics    BatchMetrics
		err        error
	}
	chunks := make([]batch, (len(queries)+24)/25)
	var wg sync.WaitGroup
	for i := range chunks {
		wg.Go(func() {
			q := queries[i*25 : min((i+1)*25, len(queries))]
			chunks[i].detections, chunks[i].metrics, chunks[i].err = detect(ctx, sources, q)
		})
	}
	wg.Wait()
	matches := map[string]Detection{}
	for i, c := range chunks {
		if c.err != nil {
			return out, c.err
		}
		out.Metrics = append(out.Metrics, c.metrics)
		expected := map[string]bool{}
		for _, q := range queries[i*25 : min((i+1)*25, len(queries))] {
			expected[q.ID] = true
		}
		for _, d := range c.detections {
			if expected[d.ID] {
				matches[d.ID] = d
				delete(expected, d.ID)
			}
		}
	}
	for _, q := range queries {
		d := matches[q.ID]
		b := normalizeBox(d.Box)
		row := Extraction{Description: q.Description, Index: d.Image, Label: d.Label, Box: b, Status: "missing"}
		if b != nil && d.Image != nil {
			for _, s := range sources {
				if s.Index != *d.Image {
					continue
				}
				bounds := s.Pixels.Bounds()
				w, h := float64(bounds.Dx())/1000, float64(bounds.Dy())/1000
				crop := imaging.Crop(s.Pixels, image.Rect(int(math.Floor(b[1]*w)), int(math.Floor(b[0]*h)), int(math.Ceil(b[3]*w)), int(math.Ceil(b[2]*h))).Add(bounds.Min))
				var buf bytes.Buffer
				if err := png.Encode(&buf, crop); err == nil {
					row.Status = "ok"
					row.PNG = buf.Bytes()
				} else {
					row.Status = "error"
				}
				break
			}
		}
		if row.Status != "ok" {
			out.Error = "Gemini did not return usable bounding boxes for every requested asset."
		}
		out.Assets = append(out.Assets, row)
	}
	return out, nil
}
