package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/providers"
	"sync/atomic"
	"testing"
	"time"
)

func TestImageToolBatches(t *testing.T) {
	var active, peak atomic.Int32
	var done atomic.Int32
	batchImages(43, func(i int) {
		n := active.Add(1)
		for v := peak.Load(); n > v && !peak.CompareAndSwap(v, n); v = peak.Load() {
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
		done.Add(1)
	})
	if done.Load() != 43 || peak.Load() > 20 {
		t.Fatal(done.Load(), peak.Load())
	}
}
func TestExtractToolResults(t *testing.T) {
	b, e := os.ReadFile("../../testdata/parity/reference.png")
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"complete", "partial", "missing", "error"} {
		t.Run(mode, func(t *testing.T) {
			box := Toolbox{Images: []string{assets.DataURL(b, "image/png")}, GeminiKey: "fixture", Store: assets.NewStore(t.TempDir(), "http://localhost:7001")}
			box.Detect = func(ctx context.Context, s []assets.SourceImage, q []assets.AssetQuery) ([]assets.Detection, assets.BatchMetrics, error) {
				var d []assets.Detection
				for i, v := range q {
					if mode == "error" {
						return nil, assets.BatchMetrics{}, errors.New("detector failed")
					}
					if mode == "missing" || mode == "partial" && i > 0 {
						continue
					}
					n := 1
					d = append(d, assets.Detection{ID: v.ID, Box: []float64{0, 0, 1000, 1000}, Image: &n})
				}
				return d, assets.BatchMetrics{}, nil
			}
			r := box.Execute(context.Background(), providers.Call{Name: "extract_assets", Arguments: Object{"asset_descriptions": []any{"icon", "logo"}}})
			ok := mode == "complete" || mode == "partial"
			if r.OK != ok {
				t.Fatal(r)
			}
			n := 0
			if ok {
				n = 1
				if mode == "complete" {
					n = 2
				}
			}
			if len(r.Media) != n {
				t.Fatal(fmt.Sprint(mode, r.Summary))
			}
		})
	}
}
