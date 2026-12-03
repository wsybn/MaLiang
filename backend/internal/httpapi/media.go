package httpapi

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/preview"
)

var protocol = regexp.MustCompile("^[A-Za-z][A-Za-z0-9+.\\-]*:")

func normalizeURL(target string) (string, error) {
	target = strings.TrimSpace(target)
	scheme := strings.ToLower(strings.TrimSuffix(protocol.FindString(target), ":"))
	if scheme == "http" || scheme == "https" {
		return target, nil
	}
	if scheme == "file" || scheme == "ftp" {
		return "", errors.New("Unsupported protocol: " + scheme)
	}
	return "https://" + target, nil
}
func captureURL(ctx context.Context, client *http.Client, target, key string) (string, error) {
	query := url.Values{"access_key": {key}, "url": {target}, "full_page": {"true"}, "device_scale_factor": {"1"}, "format": {"png"}, "block_ads": {"true"}, "block_cookie_banners": {"true"}, "block_trackers": {"true"}, "cache": {"false"}, "viewport_width": {"1280"}, "viewport_height": {"832"}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.screenshotone.com/take?"+query.Encode(), nil)
	if err != nil {
		return "", errors.New("Error taking screenshot")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("Error taking screenshot")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || len(b) == 0 {
		return "", errors.New("Error taking screenshot")
	}
	return assets.DataURL(b, "image/png"), nil
}

func bodyStrings(w http.ResponseWriter, r *http.Request, required ...string) (map[string]*string, bool) {
	input, ok := objectBody(w, r)
	if !ok {
		return nil, false
	}
	out := map[string]*string{}
	errs := []fieldError{}
	for _, field := range required {
		key, nullable := strings.CutSuffix(field, "?")
		raw, present := input[key]
		if !present {
			if !nullable {
				errs = append(errs, missingField(key, input))
			}
			continue
		}
		var value *string
		if err := json.Unmarshal(raw, &value); err != nil || (value == nil && !nullable) {
			errs = append(errs, fieldError{"string_type", []any{"body", key}, "Input should be a valid string", raw})
		} else {
			out[key] = value
		}
	}
	if len(errs) > 0 {
		validationErrors(w, errs)
		return nil, false
	}
	return out, true
}

// Starlette hashes the Python float spelling of st_mtime and the byte count.
func assetETag(info os.FileInfo) string {
	mt := info.ModTime()
	seconds := float64(mt.Unix()) + float64(mt.Nanosecond())/1e9
	magnitude := math.Abs(seconds)
	var stamp string
	if magnitude != 0 && (magnitude < 1e-4 || magnitude >= 1e16) {
		stamp = strconv.FormatFloat(seconds, 'e', -1, 64)
	} else {
		stamp = strconv.FormatFloat(seconds, 'f', -1, 64)
		if !strings.Contains(stamp, ".") {
			stamp += ".0"
		}
	}
	return fmt.Sprintf(`"%x"`, md5.Sum([]byte(stamp+"-"+strconv.FormatInt(info.Size(), 10))))
}

func registerMedia(m *http.ServeMux, c config.Config, b preview.Renderer) {
	m.HandleFunc("GET /api/capabilities", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, 200, map[string]bool{"screenshot_preview": b.Available()})
	})
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	m.HandleFunc("POST /api/screenshot", func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodyStrings(w, r, "url", "apiKey")
		if !ok {
			return
		}
		target, err := normalizeURL(*body["url"])
		if err != nil {
			Detail(w, 500, err.Error())
			return
		}
		img, err := captureURL(r.Context(), client, target, *body["apiKey"])
		if err != nil {
			Detail(w, 500, "Error capturing screenshot: "+err.Error())
			return
		}
		JSON(w, 200, map[string]string{"url": img})
	})
	m.HandleFunc("GET /local-assets/{asset...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("asset")
		if !filepath.IsLocal(name) {
			Detail(w, 404, "Not Found")
			return
		}
		root, err := os.OpenRoot(c.Assets)
		if err != nil {
			Detail(w, 404, "Not Found")
			return
		}
		defer root.Close()
		f, err := root.Open(name)
		if err != nil {
			Detail(w, 404, "Not Found")
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			Detail(w, 404, "Not Found")
			return
		}
		w.Header().Set("ETag", assetETag(st))
		http.ServeContent(w, r, name, st.ModTime(), f)
	})
	registerExport(m)
}
