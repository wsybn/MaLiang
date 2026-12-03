package costs

import (
	"math"
	"testing"
)

func TestAccounting(t *testing.T) {
	u := Usage{Input: 100, Output: 50, CacheRead: 20, Total: 170}
	u.Add(Usage{})
	if u.Total != 170 {
		t.Fatal(u)
	}
	u.Add(Usage{Input: 300, CacheWrite: 100, CacheRead: 80, Total: 480})
	if u.Total != 650 || u.Input != 400 || math.Abs(u.CacheHitPercent()-100.*100/600) > 1e-12 {
		t.Fatal(u)
	}
	if (Usage{}).CacheHitPercent() != 0 {
		t.Fatal("empty usage")
	}
	if u.Cost("unlisted") != nil {
		t.Fatal("unknown price")
	}
	if p := u.Cost("claude-sonnet-4-6"); p == nil || math.Abs(*p-(400.*3+50*15+100*.3+100*3.75)/1e6) > 1e-10 {
		t.Fatal(p)
	}
}
