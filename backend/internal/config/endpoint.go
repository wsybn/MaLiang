package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

const officialOpenAI = "https://api.openai.com/v1"

func canonicalEndpoint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("Invalid model endpoint")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

func (c Config) IsDeepSeek(raw string) bool {
	endpoint, err := canonicalEndpoint(raw)
	if err != nil {
		return false
	}
	gateway, err := canonicalEndpoint(c.DeepSeekBaseURL)
	return endpoint == "https://api.deepseek.com" || endpoint == "https://api.deepseek.com/v1" || (err == nil && endpoint == gateway)
}

// OpenAICredentials resolves the URL and key together so a client-supplied
// endpoint cannot receive a server credential intended for another endpoint.
func (c Config) OpenAICredentials(requestKey, requestURL string) (key, endpoint string, err error) {
	defaultURL := c.OpenAIBaseURL
	if defaultURL == "" {
		defaultURL = officialOpenAI
	}
	endpoint = defaultURL
	if requestURL != "" {
		endpoint = requestURL
	}
	canonical, err := canonicalEndpoint(endpoint)
	if err != nil {
		return "", "", err
	}
	if requestKey != "" {
		return requestKey, endpoint, nil
	}
	if c.OpenAIKey == "" {
		return "", endpoint, nil
	}
	trusted, defaultErr := canonicalEndpoint(defaultURL)
	gateway, gatewayErr := canonicalEndpoint(c.DeepSeekBaseURL)
	if defaultErr == nil && canonical == trusted {
		return c.OpenAIKey, defaultURL, nil
	}
	if gatewayErr == nil && canonical == gateway {
		return c.OpenAIKey, c.DeepSeekBaseURL, nil
	}
	return "", "", fmt.Errorf("A custom model endpoint requires its own API key")
}
