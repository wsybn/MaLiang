// Package preview renders generated pages in isolated Chromium browser contexts.
package preview

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"sync"
	"time"
)

type Renderer interface {
	Available() bool
	Capture(context.Context, string, string, bool) ([]byte, error)
}

type Chromium struct {
	mu         sync.Mutex
	ctx        context.Context
	stop       context.CancelFunc
	closed     bool
	retryAfter time.Time
}

func (b *Chromium) browser() context.Context {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	if b.ctx != nil {
		select {
		case <-chromedp.FromContext(b.ctx).Browser.LostConnection:
			b.stop()
			b.ctx, b.stop = nil, nil
		default:
			return b.ctx
		}
	}
	if time.Now().Before(b.retryAfter) {
		return nil
	}
	alloc, cancel := chromedp.NewExecAllocator(context.Background(), chromedp.DefaultExecAllocatorOptions[:]...)
	ctx, closeBrowser := chromedp.NewContext(alloc)
	stop := func() { closeBrowser(); cancel() }
	timer := time.AfterFunc(15*time.Second, cancel)
	err := chromedp.Do(ctx, chromedp.Navigate("about:blank"))
	if !timer.Stop() || err != nil {
		stop()
		b.retryAfter = time.Now().Add(5 * time.Second)
		return nil
	}
	b.ctx, b.stop = ctx, stop
	return ctx
}

func (b *Chromium) Available() bool { return b.browser() != nil }

func (b *Chromium) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.stop != nil {
		b.stop()
		b.ctx, b.stop = nil, nil
	}
}

func (b *Chromium) Capture(parent context.Context, html, device string, full bool) ([]byte, error) {
	browser := b.browser()
	if browser == nil {
		return nil, errors.New("Chromium unavailable")
	}
	ctx, closeTab := chromedp.NewContext(browser, chromedp.WithNewBrowserContext())
	defer closeTab()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	stop := context.AfterFunc(parent, cancel)
	defer stop()
	width, height := int64(1280), int64(832)
	if device == "mobile" {
		width, height = 342, 684
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, height)); err != nil {
		return nil, err
	}
	// A data document has an opaque origin and cannot read the backend's filesystem.
	doc := "data:text/html;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(html))
	load, stopLoad := context.WithTimeout(ctx, 15*time.Second)
	err := chromedp.Do(load, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		events := chromedp.Events(ctx, page.LifecycleEvent)
		nav, err := cdp.Call(ctx, target, page.Navigate, page.NavigateParams{URL: doc})
		if err != nil {
			return err
		}
		if nav.ErrorText != "" {
			return errors.New(nav.ErrorText)
		}
		for event, err := range events {
			if err != nil {
				return err
			}
			if event.FrameID == nav.FrameID && event.LoaderID == nav.LoaderID && event.Name == "networkIdle" {
				return nil
			}
		}
		return ctx.Err()
	}))
	stopLoad()
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	_, _ = chromedp.Run(ctx, chromedp.Evaluate[bool]("Promise.race([document.fonts.ready,new Promise(r=>setTimeout(r,1000))]).then(()=>true)", chromedp.EvalAwaitPromise))
	if err := chromedp.Do(ctx, chromedp.Sleep(250*time.Millisecond)); err != nil {
		return nil, err
	}
	if full {
		return chromedp.Run(ctx, chromedp.FullScreenshot(100))
	}
	return chromedp.Run(ctx, chromedp.CaptureScreenshot())
}
