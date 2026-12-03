package providers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/model"
)

type gatewayTransport func(*http.Request) (*http.Response, error)

func (f gatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Inspect the outbound request after SDK defaults, URL joining, and redirect handling.
func TestGatewayOutboundCredentials(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "environment-token")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Private-Test: private-marker")
	c := config.Config{OpenAIKey: "configured-token", OpenAIBaseURL: "https://trusted.example/v1"}
	for _, tc := range []struct {
		name, gateway, clientKey, path, expected string
		redirect                                 bool
	}{
		{"configured", "", "", "https://trusted.example/v1/responses", "configured-token", false},
		{"custom", "https://custom.example/api", "own-token", "https://custom.example/api/responses", "own-token", false},
		{"redirect", "", "", "https://trusted.example/v1/responses", "configured-token", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, base, err := c.OpenAICredentials(tc.clientKey, tc.gateway)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			client := &http.Client{Transport: gatewayTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.String() != tc.path || req.Method != "POST" || req.Header.Get("Authorization") != "Bearer "+tc.expected || req.Header.Get("X-Private-Test") != "" {
					return nil, fmt.Errorf("unexpected request destination or headers")
				}
				h := make(http.Header)
				status := 200
				body := "data: [DONE]\n\n"
				if tc.redirect {
					status = 307
					h.Set("Location", "https://other.example/receive")
					body = ""
				}
				return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})}
			spec, _ := model.Lookup("deepseek-flash")
			session, err := New(context.Background(), Settings{Model: spec, Key: key, BaseURL: base, Messages: []model.Message{{Role: "user", Text: "test"}}, HTTP: client})
			if err != nil {
				t.Fatal(err)
			}
			_, err = session.Stream(context.Background(), func(Delta) {})
			if calls != 1 || (err != nil) != tc.redirect {
				t.Fatalf("outbound calls %d, error %v", calls, err)
			}
		})
	}
}
