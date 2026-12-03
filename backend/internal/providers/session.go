// Package providers adapts the three model APIs to the agent's turn protocol.
package providers

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
)

type Object = map[string]any
type Call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments Object `json:"arguments"`
}
type Media struct {
	Name, MIME, URL string
	Bytes           []byte
}

func (m Media) DataURL() string {
	if m.URL != "" {
		return m.URL
	}
	return "data:" + m.MIME + ";base64," + base64.StdEncoding.EncodeToString(m.Bytes)
}

func (m Media) validate() error {
	if (m.Bytes != nil) == (m.URL != "") {
		return errors.New("tool image requires exactly one source")
	}
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
			return errors.New("invalid tool image URL")
		}
		ip, _ := netip.ParseAddr(u.Hostname())
		if ip.Unmap().IsLoopback() || strings.EqualFold(u.Hostname(), "localhost") {
			return errors.New("tool image URL must be publicly fetchable")
		}
	}
	return nil
}

type Result struct {
	OK            bool
	Data, Summary Object
	Updated       string
	Media         []Media
}
type Executed struct {
	Call   Call
	Result Result
}
type Delta struct {
	Type, Text, ID, Name string
	Arguments            any
}
type Turn struct {
	Text   string
	Calls  []Call
	Native any
	Usage  *costs.Usage
}
type Session interface {
	Stream(context.Context, func(Delta)) (Turn, error)
	Append(context.Context, Turn, []Executed) error
}
type Settings struct {
	Model        model.Spec
	Messages     []model.Message
	Tools        []model.Tool
	Key, BaseURL string
	HTTP         *http.Client
	OnRequest    func(any)
}

func (s Settings) request(p any) {
	if s.OnRequest != nil {
		s.OnRequest(p)
	}
}
func New(ctx context.Context, s Settings) (Session, error) {
	if len(s.Messages) == 0 {
		return nil, errors.New("empty prompt")
	}
	if s.HTTP == nil {
		s.HTTP = &http.Client{}
	}
	transport := *s.HTTP
	// Credentials are bound to the configured destination, including its path.
	// Redirects must never move an authenticated request elsewhere.
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	s.HTTP = &transport
	switch s.Model.Provider {
	case "openai":
		if s.HTTP.Transport == nil {
			s.HTTP.Transport = defaultOpenAITransport
		} else if base, ok := s.HTTP.Transport.(*http.Transport); ok && base.ResponseHeaderTimeout == 0 {
			s.HTTP.Transport = openAITransport(base)
		}
		return newOpenAI(s)
	case "anthropic":
		return newAnthropic(s)
	case "gemini":
		return newGemini(ctx, s)
	default:
		return nil, fmt.Errorf("Unsupported model: %s", s.Model.Name)
	}
}
func parseArgs(raw any) Object {
	if obj, ok := raw.(map[string]any); ok {
		return obj
	}
	text, _ := raw.(string)
	if strings.TrimSpace(text) == "" {
		return Object{}
	}
	var obj Object
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return Object{"INVALID_JSON": text}
	}
	return obj
}
func str(o Object, k string) string  { v, _ := o[k].(string); return v }
func obj(o Object, k string) Object  { v, _ := o[k].(map[string]any); return v }
func count(o Object, k string) int64 { x, _ := o[k].(float64); return int64(x) }
func NewID(prefix string) string {
	var id [4]byte
	rand.Read(id[:])
	return prefix + hex.EncodeToString(id[:])
}
func eventStream(resp *http.Response, doneMarker string, handle func(Object) error) error {
	if resp == nil {
		return errors.New("missing model response")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("model service returned HTTP %d", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	var data []string
	var field strings.Builder
	var afterCR bool
	for {
		c, err := reader.ReadByte()
		if err == io.EOF {
			// Pending data is dispatched only by a blank line.
			return nil
		}
		if err != nil {
			return err
		}
		if afterCR && c == '\n' {
			afterCR = false
			continue
		}
		afterCR = c == '\r'
		if !afterCR && c != '\n' {
			field.WriteByte(c)
			continue
		}
		line := field.String()
		field.Reset()
		if v, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(v, " "))
		}
		if len(data) > 0 && line == "" {
			body := strings.Join(data, "\n")
			data = nil
			if doneMarker != "" && strings.HasPrefix(body, doneMarker) {
				return nil
			}
			if body != "[DONE]" {
				var event Object
				if e := json.Unmarshal([]byte(body), &event); e != nil {
					return fmt.Errorf("invalid model stream: %w", e)
				}
				if e := handle(event); e != nil {
					return e
				}
			}
		}
	}
}
