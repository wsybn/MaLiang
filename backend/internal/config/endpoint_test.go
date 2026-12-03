package config

import "testing"

func TestCredentialDestination(t *testing.T) {
	c := Config{OpenAIKey: "server-key", DeepSeekBaseURL: "https://gateway.example/approved/v1"}
	for _, tt := range []struct {
		requestURL, key string
		wantKey         string
		rejected        bool
	}{
		{"", "", "server-key", false},
		{"https://API.OPENAI.COM:443/v1/", "", "server-key", false},
		{"https://gateway.example/approved/v1/", "", "server-key", false},
		{"https://gateway.example/other/v1", "", "", true},
		{"https://gateway.example.evil.test/approved/v1", "", "", true},
		{"https://custom.example/v1", "browser-key", "browser-key", false},
	} {
		key, _, err := c.OpenAICredentials(tt.key, tt.requestURL)
		if key != tt.wantKey || (err != nil) != tt.rejected {
			t.Errorf("%s: credentials resolution mismatch", tt.requestURL)
		}
	}
}
