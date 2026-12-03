package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/evals"
	"time"
)

func run() error {
	live := flag.Bool("live", false, "allow paid Gemini requests")
	out := flag.String("output-dir", "", "artifact directory")
	threshold := flag.Float64("iou-threshold", .5, "minimum intersection over union")
	flag.Parse()
	if !*live {
		return errors.New("Live API calls are disabled by default. Re-run with --live to opt in.")
	}
	if math.IsNaN(*threshold) || *threshold < 0 || *threshold > 1 {
		return errors.New("--iou-threshold must be between 0 and 1")
	}
	cfg, e := config.Load(".")
	if e != nil {
		return e
	}
	if cfg.GeminiKey == "" {
		return errors.New("Missing GEMINI_API_KEY")
	}
	dir := *out
	if dir == "" {
		dir = filepath.Join("evals_data", "asset_extraction_benchmark", time.Now().Format("20060102_150405"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return evals.Benchmark(ctx, cfg.GeminiKey, dir, *threshold)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
