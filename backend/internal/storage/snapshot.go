// Package storage retains the on-disk layout used by existing self-hosted installations.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"screenshot-to-code/backend/internal/assets"
)

type Snapshots struct {
	Store  assets.Store
	remote *http.Client
}

func NewSnapshots(store assets.Store, trusted string) (*Snapshots, error) {
	client, err := assets.SnapshotClient(trusted)
	if err != nil {
		return nil, err
	}
	return &Snapshots{store, client}, nil
}

var localReference = regexp.MustCompile(`(?:https?://[^\s"'()<>?#]+)?/local-assets/[^\s"'()<>?#]+`)
var remoteReference = regexp.MustCompile(`(?:src|srcset|href)\s*=\s*["'](https?://[^\s"'<>]+)["']|url\(\s*["']?(https?://[^\s"')]+)["']?\s*\)`)
var deliveryReference = regexp.MustCompile(`https?://[^\s"'\\<>]*replicate\.delivery/[^\s"'\\<>]+`)

func imageExtension(raw, mimeType string) string {
	u, _ := url.Parse(raw)
	if u != nil {
		ext := strings.ToLower(filepath.Ext(u.Path))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".avif", ".ico":
			return ext
		}
	}
	kind, _, _ := strings.Cut(strings.ToLower(mimeType), ";")
	switch kind {
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	case "image/x-icon":
		return ".ico"
	}
	if s, ok := strings.CutPrefix(kind, "image/"); ok {
		switch s {
		case "png", "gif", "webp", "avif", "ico":
			return "." + s
		}
	}
	return ".bin"
}
func delivery(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "replicate.delivery" || strings.HasSuffix(h, ".replicate.delivery")
}
func hashPrefix(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:6]) }
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0644)
}

func (s *Snapshots) captureRemote(ctx context.Context, raw string) ([]byte, string, error) {
	b, ct, err := assets.Download(ctx, s.remote, raw)
	if err != nil {
		return nil, "", err
	}
	kind := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if kind != "" && !strings.HasPrefix(kind, "image/") && kind != "application/octet-stream" {
		return nil, "", fmt.Errorf("remote response is not an image")
	}
	if kind == "" || kind == "application/octet-stream" {
		kind = http.DetectContentType(b)
		if !strings.HasPrefix(kind, "image/") && !strings.Contains(strings.ToLower(string(b[:min(len(b), 512)])), "<svg") && !(len(b) > 12 && string(b[4:8]) == "ftyp" && (string(b[8:12]) == "avif" || string(b[8:12]) == "avis")) {
			return nil, "", fmt.Errorf("remote response is not an image")
		}
	}
	return b, imageExtension(raw, ct), nil
}

// CSS functions in earlier layers can contain colors or URLs of their own.
// Walk back over closed functions so their markers cannot qualify this path.
func hasEnclosingURLSuffix(token string) bool {
	if !strings.ContainsAny(token, "?#") {
		return false
	}
	fn := len(token) - len("url(")
	if fn < 1 || !strings.ContainsRune(":,(", rune(token[fn-1])) || !strings.EqualFold(token[fn:], "url(") {
		return true
	}
	prefix := token[:fn]
	if brace := strings.LastIndexByte(prefix, '{'); brace >= 0 {
		prefix = prefix[brace+1:]
		prefix = prefix[strings.LastIndexByte(prefix, ';')+1:]
	}
	depth := 0
	for i := len(prefix) - 1; i >= 0; i-- {
		switch prefix[i] {
		case ')':
			depth++
		case '(':
			if depth > 0 {
				depth--
			}
		case '?', '#':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// An embedded image path in a query or fragment belongs to its enclosing URL.
func completeAssetReference(html string, start, end int) bool {
	const space = " \t\n\r\f"
	const quotes = "\"'`"
	prefix := html[:start]
	token := prefix[strings.LastIndexAny(prefix, space+quotes+"<>")+1:]
	if hasEnclosingURLSuffix(token) {
		return false
	}
	if start > 0 && !strings.ContainsRune(space+quotes+"(=>,", rune(html[start-1])) {
		return false
	}
	if end == len(html) {
		return true
	}
	if html[end] == ')' {
		return strings.HasSuffix(strings.TrimRight(html[:start], space), "(")
	}
	return strings.ContainsRune(space+quotes+"<>", rune(html[end]))
}

func localReferenceEnd(html string, start, end int) int {
	if end == len(html) || (html[end] != '?' && html[end] != '#') {
		return end
	}
	// A quoted query may contain parentheses. In an unquoted CSS url(),
	// the closing parenthesis terminates the reference.
	delimiters := " \t\n\r\f<>\"'`()"
	if start > 0 && strings.ContainsRune("\"'`", rune(html[start-1])) {
		delimiters = " \t\n\r\f<>" + html[start-1:start]
	}
	if n := strings.IndexAny(html[end:], delimiters); n >= 0 {
		return end + n
	}
	return len(html)
}

func (s *Snapshots) Save(ctx context.Context, dir, html, assetBaseURL string, savedAssetFiles map[string]string) error {
	target := filepath.Join(dir, "assets")
	if err := os.MkdirAll(target, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "final.html"), []byte(html), 0644); err != nil {
		return err
	}
	manifest := []map[string]any{}
	replacements := map[string]string{}
	var spans [][2]int
	seen := map[string]bool{}
	used := map[string]bool{}
	copies := map[string]string{}
	unique := func(name string) string {
		candidate := name
		ext := filepath.Ext(name)
		for i := 1; used[candidate]; i++ {
			candidate = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, ext), i, ext)
		}
		used[candidate] = true
		return candidate
	}
	configuredBase, _ := url.Parse(s.Store.BaseURL)
	var runOrigin string
	if base, err := url.Parse(assetBaseURL); err == nil && (base.Path == "" || base.Path == "/") && base.RawQuery == "" && !base.ForceQuery && base.Fragment == "" {
		runOrigin, _ = assets.SnapshotOrigin(base)
	}
	for _, span := range localReference.FindAllStringIndex(html, -1) {
		span[1] = localReferenceEnd(html, span[0], span[1])
		if !completeAssetReference(html, span[0], span[1]) {
			continue
		}
		raw := html[span[0]:span[1]]
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		name, ok := strings.CutPrefix(u.Path, "/local-assets/")
		if !ok {
			continue
		}
		// Absolute URLs for other hosts can legitimately point at a separate image store.
		if u.IsAbs() {
			host := strings.ToLower(u.Hostname())
			configured := configuredBase != nil && strings.EqualFold(u.Host, configuredBase.Host)
			origin, err := assets.SnapshotOrigin(u)
			fromRun := err == nil && origin == runOrigin
			if !configured && !fromRun && host != "localhost" && host != "127.0.0.1" && host != "::1" {
				name, ok = savedAssetFiles[raw]
				if !ok {
					continue
				}
			}
		}
		if !seen[raw] {
			seen[raw] = true
			entry := map[string]any{"url": raw, "kind": "local", "status": "missing"}
			if saved, ok := copies[name]; ok {
				entry["file"] = "assets/" + saved
				entry["status"] = "deduped"
			} else if b, err := s.Store.ReadLocal(name); err == nil {
				saved := unique(filepath.Base(name))
				if err := os.WriteFile(filepath.Join(target, saved), b, 0644); err != nil {
					return err
				}
				entry["file"] = "assets/" + saved
				entry["bytes"] = len(b)
				entry["status"] = "copied"
				copies[name] = saved
			}
			manifest = append(manifest, entry)
		}
		if saved, ok := copies[name]; ok {
			spans = append(spans, [2]int{span[0], span[1]})
			archived := "assets/" + url.PathEscape(saved)
			if i := strings.IndexAny(raw, "?#"); i >= 0 {
				archived += raw[i:]
			}
			replacements[raw] = archived
		}
	}
	var remoteSpans [][2]int
	for _, m := range remoteReference.FindAllStringSubmatchIndex(html, -1) {
		start, end := m[2], m[3]
		if start < 0 {
			start, end = m[4], m[5]
		}
		raw := html[start:end]
		if imageExtension(raw, "") != ".bin" || delivery(raw) {
			remoteSpans = append(remoteSpans, [2]int{start, end})
		}
	}
	for _, span := range deliveryReference.FindAllStringIndex(html, -1) {
		if delivery(html[span[0]:span[1]]) {
			remoteSpans = append(remoteSpans, [2]int{span[0], span[1]})
		}
	}
	for _, span := range remoteSpans {
		if !completeAssetReference(html, span[0], span[1]) {
			continue
		}
		spans = append(spans, span)
		raw := html[span[0]:span[1]]
		if seen[raw] {
			continue
		}
		seen[raw] = true
		entry := map[string]any{"url": raw, "kind": "remote"}
		b, ext, err := s.captureRemote(ctx, raw)
		if err != nil {
			entry["status"] = "failed"
			entry["error"] = err.Error()
		} else {
			digest := hashPrefix(b)
			saved := unique("remote_" + digest + ext)
			if err := os.WriteFile(filepath.Join(target, saved), b, 0644); err != nil {
				return err
			}
			entry["file"] = "assets/" + saved
			entry["sha256"] = digest
			entry["bytes"] = len(b)
			entry["status"] = "downloaded"
			replacements[raw] = "assets/" + saved
		}
		manifest = append(manifest, entry)
	}
	// Apply successful replacements only at the reference that produced them.
	sort.Slice(spans, func(i, j int) bool {
		if spans[i][0] == spans[j][0] {
			return spans[i][1] > spans[j][1]
		}
		return spans[i][0] < spans[j][0]
	})
	var archivedHTML strings.Builder
	lastEdit := 0
	for _, span := range spans {
		if span[0] < lastEdit {
			continue
		}
		if saved, ok := replacements[html[span[0]:span[1]]]; ok {
			archivedHTML.WriteString(html[lastEdit:span[0]])
			archivedHTML.WriteString(saved)
			lastEdit = span[1]
		}
	}
	archivedHTML.WriteString(html[lastEdit:])
	if err := os.WriteFile(filepath.Join(dir, "final_selfcontained.html"), []byte(archivedHTML.String()), 0644); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "assets_manifest.json"), manifest)
}
