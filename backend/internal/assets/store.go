package assets

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Store struct{ Directory, Temporary, BaseURL string }
type Saved struct {
	ID   string `json:"asset_id"`
	URL  string `json:"public_url"`
	MIME string `json:"content_type"`
}
type metadata struct {
	ID   string `json:"asset_id"`
	MIME string `json:"content_type"`
	Base string `json:"asset_base_url"`
}

var extensions = map[string]string{"image/gif": ".gif", "image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}
var idPattern = regexp.MustCompile("^tmp_asset_[0-9a-f]{24}$")

func NewStore(dir, base string) Store {
	return Store{dir, filepath.Join(os.TempDir(), "screenshot-to-code-assets"), base}
}
func RequestBase(r *http.Request) string {
	first := func(s string) string { p, _, _ := strings.Cut(s, ","); return strings.TrimSpace(p) }
	host := first(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	proto := first(r.Header.Get("X-Forwarded-Proto"))
	switch proto {
	case "wss", "https":
		proto = "https"
	case "ws", "http":
		proto = "http"
	default:
		proto = "http"
		if r.TLS != nil {
			proto = "https"
		}
	}
	return proto + "://" + host
}
func ImageData(raw string) ([]byte, string, error) {
	header, payload, ok := strings.Cut(raw, ",")
	if !ok || !strings.HasPrefix(header, "data:image/") {
		return nil, "", errors.New("invalid image data URL")
	}
	kind, _, _ := strings.Cut(header[5:], ";")
	kind = strings.ToLower(kind)
	if len(payload) > base64.StdEncoding.EncodedLen(MaxBytes) {
		return nil, "", errors.New("asset exceeds size limit")
	}
	b, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(b) > MaxBytes || strings.ContainsAny(payload, "\r\n") {
		return nil, "", errors.New("invalid image data")
	}
	return b, kind, nil
}
func DataURL(b []byte, mimeType string) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(b)
}
func digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:12]) }
func writeAtomic(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(b)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}
func (s Store) Stage(raw string) (string, error) {
	b, kind, err := ImageData(raw)
	ext := extensions[kind]
	if err != nil || ext == "" {
		return "", nil
	}
	id := "tmp_asset_" + digest(b)
	if err := writeAtomic(s.Temporary, id+ext, b); err != nil {
		return "", err
	}
	meta, err := json.Marshal(metadata{id, kind, s.BaseURL})
	if err != nil {
		return "", err
	}
	return id, writeAtomic(s.Temporary, id+".json", meta)
}
func (s Store) Save(b []byte, kind string) (Saved, error) {
	ext := extensions[kind]
	if ext == "" || len(b) > MaxBytes {
		return Saved{}, errors.New("unsupported asset")
	}
	hash := digest(b)
	name := "asset_" + hash + ext
	if err := writeAtomic(s.Directory, name, b); err != nil {
		return Saved{}, err
	}
	return Saved{"tmp_asset_" + hash, strings.TrimRight(s.BaseURL, "/") + "/local-assets/" + name, kind}, nil
}
func (s Store) Promote(id string) (Saved, error) {
	if !idPattern.MatchString(id) {
		return Saved{}, os.ErrNotExist
	}
	temp := Store{Directory: s.Temporary}
	b, err := temp.ReadLocal(id + ".json")
	if err != nil {
		return Saved{}, err
	}
	var m metadata
	if err = json.Unmarshal(b, &m); err != nil {
		return Saved{}, err
	}
	// Older staging metadata sometimes only contains the public base URL.
	s.BaseURL = m.Base
	for _, kind := range []string{"image/gif", "image/jpeg", "image/png", "image/webp"} {
		data, err := temp.ReadLocal(id + extensions[kind])
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Saved{}, err
		}
		saved, err := s.Save(data, kind)
		if m.MIME != "" {
			saved.MIME = m.MIME
		}
		return saved, err
	}
	return Saved{}, os.ErrNotExist
}
func GuessMIME(raw string) string {
	u, err := url.Parse(raw)
	if err == nil {
		if m := mime.TypeByExtension(filepath.Ext(u.Path)); m != "" {
			return strings.Split(m, ";")[0]
		}
	}
	return "image/png"
}
func (s Store) Local(raw string) ([]byte, string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return nil, "", false
	}
	name, ok := strings.CutPrefix(u.Path, "/local-assets/")
	if !ok || !filepath.IsLocal(name) {
		return nil, "", false
	}
	b, err := s.ReadLocal(name)
	return b, GuessMIME(raw), err == nil
}

// ReadLocal confines every path component, including symlinks, to the asset directory.
func (s Store) ReadLocal(name string) ([]byte, error) {
	if !filepath.IsLocal(name) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(s.Directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	st, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxBytes {
		return nil, os.ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if len(data) > MaxBytes {
		return nil, os.ErrInvalid
	}
	return data, err
}
func (s Store) Inline(raw string) string {
	if b, m, ok := s.Local(raw); ok {
		return DataURL(b, m)
	}
	return raw
}
