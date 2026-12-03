package preview

import (
	"bytes"
	"context"
	"github.com/chromedp/chromedp"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestChromiumSharesStartupFailure(t *testing.T) {
	var attempts atomic.Int32
	missing := filepath.Join(t.TempDir(), "missing-chromium")
	options := &chromedp.DefaultExecAllocatorOptions
	last := len(options) - 1
	original := options[last]
	t.Cleanup(func() { options[last] = original })
	options[last] = chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
		attempts.Add(1)
		cmd.Path = missing
	})
	synctest.Test(t, func(t *testing.T) {
		b := &Chromium{}
		defer b.Close()
		check := func() {
			if b.Available() {
				t.Error("missing browser reported available")
			}
		}
		check()
		var candidates sync.WaitGroup
		for range 4 {
			candidates.Go(check)
		}
		candidates.Wait()
		if n := attempts.Load(); n != 1 {
			t.Fatalf("started Chromium %d times for one probe and four candidates", n)
		}
		time.Sleep(5 * time.Second)
		check()
		if n := attempts.Load(); n != 2 {
			t.Fatalf("after cooldown: attempted %d launches, want 2", n)
		}
	})
}

func TestCloseAfterChromiumAllocationFailure(t *testing.T) {
	const child = "STC_TEST_CHROMIUM_ALLOCATION_FAILURE"
	if os.Getenv(child) == "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		// A regular file cannot contain Chromium's temporary profile directory.
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(key, executable)
		}
		b := &Chromium{}
		if b.Available() {
			t.Fatal("Chromium unexpectedly started")
		}
		b.Close()
		b.Close()
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCloseAfterChromiumAllocationFailure$")
	cmd.Env = append(os.Environ(), child+"=1")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("Chromium cleanup did not finish: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("Chromium allocation failure subprocess: %v\n%s", err, output)
	}
}

func TestChromiumRestartsAfterBrowserExit(t *testing.T) {
	b := &Chromium{}
	defer b.Close()
	if !b.Available() {
		if os.Getenv("STC_REQUIRE_CHROMIUM") == "1" {
			t.Fatal("Chromium could not launch")
		}
		t.Skip("Chromium could not launch")
	}
	browser := chromedp.FromContext(b.ctx).Browser
	if err := browser.Process().Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-browser.LostConnection:
	case <-time.After(5 * time.Second):
		t.Fatal("browser did not disconnect")
	}
	results := make(chan error, 3)
	for range 3 {
		go func() {
			raw, err := b.Capture(t.Context(), "<html>after restart</html>", "desktop", false)
			if err == nil {
				_, err = png.DecodeConfig(bytes.NewReader(raw))
			}
			results <- err
		}()
	}
	for range 3 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if chromedp.FromContext(b.ctx).Browser == browser {
		t.Error("still using disconnected browser")
	}
}

func TestChromiumViewports(t *testing.T) {
	b := &Chromium{}
	defer b.Close()
	if !b.Available() {
		if os.Getenv("STC_REQUIRE_CHROMIUM") == "1" {
			t.Fatal("the Compose backend must be able to launch Chromium")
		}
		t.Skip("Chromium could not launch")
	}
	for _, tc := range []struct {
		device        string
		width, height int
		full          bool
	}{{"desktop", 1280, 832, false}, {"mobile", 342, 1000, true}} {
		raw, err := b.Capture(context.Background(), "<style>body{margin:0;height:1000px;background:#234}</style>", tc.device, tc.full)
		if err != nil {
			t.Fatal(err)
		}
		frame, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s PNG: %v", tc.device, err)
		}
		if size := frame.Bounds().Size(); size.X != tc.width || size.Y != tc.height {
			t.Fatalf("%s PNG size = %v, want %dx%d", tc.device, size, tc.width, tc.height)
		}
		if got := color.NRGBAModel.Convert(frame.At(10, 10)); got != (color.NRGBA{R: 0x22, G: 0x33, B: 0x44, A: 0xff}) {
			t.Fatalf("%s PNG background = %v, want #223344", tc.device, got)
		}
	}
}
