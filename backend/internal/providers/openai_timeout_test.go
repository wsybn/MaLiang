package providers

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"screenshot-to-code/backend/internal/model"
)

// UseOpenAITransportForTest lets the external WebSocket regression use a short
// header timeout and trust its local TLS gateway.
func UseOpenAITransportForTest(t *testing.T, transport *http.Transport) {
	previous := defaultOpenAITransport
	defaultOpenAITransport = transport
	t.Cleanup(func() { defaultOpenAITransport = previous })
}

func TestOpenAIRequestErrorPreservesOtherCauses(t *testing.T) {
	for _, cause := range []error{
		context.Canceled,
		context.DeadlineExceeded,
		&net.DNSError{Err: "lookup timed out", IsTimeout: true},
		errors.New("net/http: timeout awaiting response headers"),
	} {
		err := &url.Error{Op: "Post", URL: "https://gateway.test", Err: cause}
		if got := openAIRequestError(err); got != err {
			t.Errorf("changed %T (%v) to %v", cause, cause, got)
		}
	}
}

func TestOpenAIResponseHeaderTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		waits := make(chan time.Duration, 3)
		transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				r, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil {
					t.Error(err)
					return
				}
				if _, err = io.Copy(io.Discard, r.Body); err != nil {
					t.Error(err)
					return
				}
				r.Body.Close()
				start := time.Now()
				// The gateway has consumed the request and keeps the connection open.
				_, _ = server.Read(make([]byte, 1))
				waits <- time.Since(start)
			}()
			return client, nil
		}}
		spec, _ := model.Lookup("gpt-5.5 (high thinking)")
		session, err := New(ctx, Settings{Model: spec, Messages: []model.Message{{Role: "user", Text: "hello"}}, Key: "fixture", BaseURL: "http://gateway.test/v1", HTTP: &http.Client{Transport: transport}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = session.Stream(ctx, func(Delta) { t.Error("unexpected delta") })
		synctest.Wait()
		var timeout net.Error
		if ctx.Err() != nil || !errors.As(err, &timeout) || !timeout.Timeout() || len(waits) != 3 {
			t.Fatalf("attempts=%d, err=%v, caller=%v", len(waits), err, ctx.Err())
		}
		close(waits)
		for wait := range waits {
			if wait != 10*time.Minute {
				t.Errorf("header wait = %v", wait)
			}
		}
	})
}

func TestOpenAIStreamReadTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		wantErr error
	}{
		{"silent", 10 * time.Minute, ErrOpenAIReadTimeout},
		{"silent inside event", 10 * time.Minute, ErrOpenAIReadTimeout},
		{"split event", 12 * time.Minute, nil},
		{"normal EOF", 0, nil},
		{"caller cancels", time.Minute, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// A longer caller deadline also lets the failing pre-fix case finish.
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
				defer cancel()
				client := &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
					body, upstream := io.Pipe()
					go func() {
						defer upstream.Close()
						io.WriteString(upstream, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"first\"}\n\n")
						if tc.name == "silent inside event" || tc.name == "caller cancels" {
							io.WriteString(upstream, "data: {\"incomplete\":\n")
						}
						switch tc.name {
						case "caller cancels":
							time.Sleep(time.Minute)
							cancel()
							fallthrough
						case "silent", "silent inside event":
							<-r.Context().Done()
							upstream.CloseWithError(r.Context().Err())
						case "split event":
							for _, part := range []string{`data: {"type":`, `"response.output_text.delta",`, "\"delta\":\" last\"}\n\n"} {
								time.Sleep(4 * time.Minute)
								io.WriteString(upstream, part)
							}
						}
					}()
					return &http.Response{StatusCode: 200, Body: body, Header: make(http.Header), Request: r}, nil
				})}
				spec, _ := model.Lookup("gpt-5.5 (high thinking)")
				session, err := New(ctx, Settings{Model: spec, Messages: []model.Message{{Role: "user", Text: "hello"}}, HTTP: client, Key: "fixture"})
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				turn, err := session.Stream(ctx, func(Delta) {})
				if !errors.Is(err, tc.wantErr) || time.Since(start) != tc.elapsed {
					t.Fatalf("stream ended after %v with %v", time.Since(start), err)
				}
				wantText := "first"
				if tc.name == "split event" {
					wantText = "first last"
				}
				if turn.Text != wantText {
					t.Fatalf("received text %q, want %q", turn.Text, wantText)
				}
			})
		})
	}
}
