package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/config"
	"strings"
	"sync"
	"time"
)

type item struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Prompt   string `json:"prompt"`
}
type result struct {
	item
	Status     string   `json:"status"`
	Total      float64  `json:"total_seconds"`
	URL        string   `json:"source_url,omitempty"`
	File       string   `json:"file,omitempty"`
	Generation *float64 `json:"generation_seconds,omitempty"`
	Download   *float64 `json:"download_seconds,omitempty"`
	Bytes      *int     `json:"bytes,omitempty"`
	Error      string   `json:"error,omitempty"`
}

func load(path string) ([]item, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	var vals []json.RawMessage
	if json.Unmarshal(b, &vals) != nil || vals == nil {
		return nil, errors.New("Prompt file must contain a JSON array.")
	}
	items := []item{}
	for i, raw := range vals {
		id := fmt.Sprintf("%03d", i+1)
		x := item{ID: id, Category: "Prompt"}
		var prompt string
		if raw[0] == '"' && json.Unmarshal(raw, &prompt) == nil {
			x.Prompt = prompt
		} else {
			var obj map[string]any
			if json.Unmarshal(raw, &obj) != nil || obj == nil {
				return nil, fmt.Errorf("Prompt item %d must be a string or object.", i+1)
			}
			x.Prompt, _ = obj["prompt"].(string)
			if strings.TrimSpace(x.Prompt) == "" {
				return nil, fmt.Errorf("Prompt item %d is missing a prompt string.", i+1)
			}
			if v, ok := obj["id"].(string); ok {
				x.ID = v
			}
			if v, ok := obj["category"].(string); ok {
				x.Category = v
			}
		}
		items = append(items, x)
	}
	return items, nil
}

var slugPattern = regexp.MustCompile("[^a-z0-9]+")

func slug(s string) string {
	v := strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if v == "" {
		return "prompt"
	}
	return v[:min(60, len(v))]
}
func seconds(d time.Duration) float64 { return math.RoundToEven(d.Seconds()*1000) / 1000 }
func runModel(ctx context.Context, name, base string, items []item, model assets.Replicate, client *http.Client) error {
	id := time.Now().Format("20060102_150405")
	dir := filepath.Join(base, id+"_"+name)
	if e := os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	since := time.Now()
	results := make([]result, len(items))
	var wg sync.WaitGroup
	for i, x := range items {
		wg.Go(func() {
			start := time.Now()
			r := result{item: x, Status: "failed"}
			var elapsedGen, elapsedDown float64
			raw, err := model.Generate(ctx, x.Prompt, name)
			if err == nil {
				generated := time.Now()
				elapsedGen = seconds(generated.Sub(start))
				u, e := url.Parse(raw)
				if e != nil {
					err = e
				} else {
					ext := filepath.Ext(u.Path)
					if ext == "" {
						ext = ".png"
					}
					file := x.ID + "_" + slug(x.Category) + ext
					if filepath.Base(file) != file || !filepath.IsLocal(file) {
						err = errors.New("invalid prompt ID for output filename")
					} else {
						data, _, e := assets.Download(ctx, client, raw)
						if e == nil {
							e = root.WriteFile(file, data, 0644)
						}
						err = e
						if err == nil {
							elapsedDown = seconds(time.Since(generated))
							length := len(data)
							r.Status = "ok"
							r.File = file
							r.URL = raw
							r.Bytes = &length
							r.Generation = &elapsedGen
							r.Download = &elapsedDown
						}
					}
				}
			}
			if err != nil {
				r.Error = err.Error()
			}
			r.Total = seconds(time.Since(start))
			results[i] = r
			if err != nil {
				fmt.Printf("failed %s %s total=%gs error=%s\n", x.ID, name, r.Total, r.Error)
			} else {
				fmt.Printf("ok %s %s generation=%gs total=%gs %s\n", x.ID, name, elapsedGen, r.Total, r.File)
			}
		})
	}
	wg.Wait()
	success := 0
	var timings strings.Builder
	timings.WriteString("id\tcategory\tstatus\tgeneration_seconds\tdownload_seconds\ttotal_seconds\tfile\tprompt\n")
	format := func(p *float64) string {
		if p == nil {
			return ""
		}
		return fmt.Sprint(*p)
	}
	for _, r := range results {
		if r.Status == "ok" {
			success++
		}
		fmt.Fprintf(&timings, "%s\t%s\t%s\t%s\t%s\t%g\t%s\t%s\n", r.ID, r.Category, r.Status, format(r.Generation), format(r.Download), r.Total, r.File, strings.ReplaceAll(r.Prompt, "\t", " "))
	}
	elapsed := seconds(time.Since(since))
	manifest := map[string]any{"run_id": id, "model_label": name, "model_path": map[string]string{"flux_2_klein": "black-forest-labs/flux-2-klein-4b", "z_image_turbo": "prunaai/z-image-turbo"}[name], "output_dir": dir, "total_wall_seconds": elapsed, "count": len(items), "success_count": success, "failure_count": len(items) - success, "results": results}
	data, e := json.MarshalIndent(manifest, "", "  ")
	if e != nil {
		return e
	}
	if e = root.WriteFile("manifest.json", data, 0644); e != nil {
		return e
	}
	if e = root.WriteFile("timings.tsv", []byte(timings.String()), 0644); e != nil {
		return e
	}
	fmt.Printf("manifest=%s\ntotal_wall_seconds=%g success=%d failure=%d\n", filepath.Join(dir, "manifest.json"), elapsed, success, len(items)-success)
	return ctx.Err()
}
func run() error {
	file := flag.String("prompt-file", "image_generation/eval_sets/recent_assets_20_prompts.json", "prompt dataset")
	dir := flag.String("output-root", "image_generation/eval_results", "output directory")
	name := flag.String("model", "z_image_turbo", "flux_2_klein, z_image_turbo or both")
	flag.Parse()
	models := []string{*name}
	switch *name {
	case "both":
		models = []string{"flux_2_klein", "z_image_turbo"}
	case "flux_2_klein", "z_image_turbo":
	default:
		return errors.New("invalid image model")
	}
	c, e := config.Load(".")
	if e != nil {
		return e
	}
	key := c.ReplicateKey
	if key == "" {
		key = c.ReplicateToken
	}
	if key == "" {
		return errors.New("Missing REPLICATE_API_KEY or REPLICATE_API_TOKEN")
	}
	items, e := load(*file)
	if e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := assets.PublicClient(60 * time.Second)
	defer client.CloseIdleConnections()
	for _, m := range models {
		if e := runModel(ctx, m, *dir, items, assets.Replicate{Key: key}, client); e != nil {
			return e
		}
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
