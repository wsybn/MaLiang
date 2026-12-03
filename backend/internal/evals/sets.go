// Package evals implements the dataset, run and session formats used by the evaluation UI.
package evals

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/storage"
	"strings"
	"sync"
	"time"
)

type Object = map[string]any
type Suite struct {
	Generation generation.Service
	manifestMu sync.Mutex
}
type SetInfo struct {
	Name    string  `json:"name"`
	Display string  `json:"display_name"`
	Created *string `json:"created_at"`
	Notes   string  `json:"notes"`
	Count   int     `json:"image_count"`
	Kind    string  `json:"kind"`
}
type ImageItem struct {
	Name string   `json:"filename"`
	SHA  string   `json:"sha256"`
	Size int64    `json:"size_bytes"`
	Tags []string `json:"tags"`
}
type Brief struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"brief"`
	Tests string `json:"tests"`
}
type Set struct {
	SetInfo
	Images []ImageItem `json:"images"`
	Briefs []Brief     `json:"briefs"`
}

var setName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._ -]*$")
var briefID = regexp.MustCompile("^[a-z0-9][a-z0-9-]*$")

func fail(status int, msg string) error { return storage.APIError{Status: status, Message: msg} }
func (s *Suite) Dir() string            { return s.Generation.DB.Config.EvalDir }
func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func (s *Suite) openSet(name string) (*os.Root, error) {
	if !setName.MatchString(name) {
		return nil, fail(400, fmt.Sprintf("Invalid eval set name: '%s'", name))
	}
	root, err := os.OpenRoot(filepath.Join(s.Dir(), "sets"))
	if err == nil {
		defer root.Close()
		sub, err := root.OpenRoot(name)
		if err == nil {
			return sub, nil
		}
	}
	return nil, fail(404, "Eval set not found: "+name)
}
func (s *Suite) Image(name, file string) (*os.File, error) {
	root, err := s.openSet(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	base := filepath.Base(file)
	if base != file || !strings.HasSuffix(strings.ToLower(base), ".png") {
		return nil, fail(400, fmt.Sprintf("Not a set image: '%s'", file))
	}
	inputs, err := root.OpenRoot("inputs")
	if err != nil {
		return nil, fail(404, "Eval set not found: "+name)
	}
	defer inputs.Close()
	f, err := inputs.Open(base)
	if err != nil {
		return nil, fail(404, "Image not found")
	}
	if st, e := f.Stat(); e != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, fail(404, "Image not found")
	}
	return f, nil
}
func (s *Suite) GetSet(name string) (Set, error) {
	out := Set{SetInfo: SetInfo{Name: name, Kind: "image"}, Images: []ImageItem{}, Briefs: []Brief{}}
	root, err := s.openSet(name)
	if err != nil {
		return out, err
	}
	defer root.Close()
	s.manifestMu.Lock()
	defer s.manifestMu.Unlock()
	meta := Object{}
	if b, e := root.ReadFile("briefs.json"); e == nil {
		out.Kind = "text"
		if json.Unmarshal(b, &meta) != nil || meta == nil {
			return out, fail(404, "Eval set not found: "+name)
		}
		items, _ := meta["briefs"].([]any)
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, body := str(m["id"]), str(m["brief"])
			if !briefID.MatchString(id) || body == "" {
				return out, fail(400, fmt.Sprintf("Invalid brief entry in %s: id='%s'", name, id))
			}
			title := str(m["title"])
			if title == "" {
				title = id
			}
			out.Briefs = append(out.Briefs, Brief{id, title, body, str(m["tests"])})
		}
		out.Count = len(out.Briefs)
	} else {
		inputs, e := root.OpenRoot("inputs")
		if e != nil {
			return out, fail(404, "Eval set not found: "+name)
		}
		defer inputs.Close()
		if b, e := root.ReadFile("manifest.json"); e == nil {
			_ = json.Unmarshal(b, &meta)
		}
		if meta == nil {
			meta = Object{}
		}
		entries, e := fs.ReadDir(inputs.FS(), ".")
		if e != nil {
			return out, e
		}
		cache, _ := meta["images"].(map[string]any)
		fresh := Object{}
		changed := len(meta) == 0
		for _, f := range entries {
			name := f.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".png") {
				continue
			}
			st, e := inputs.Stat(name)
			if e != nil || !st.Mode().IsRegular() {
				continue
			}
			record, _ := cache[name].(map[string]any)
			tags := []string{}
			if raw, ok := record["tags"].([]any); ok {
				for _, v := range raw {
					if tag, ok := v.(string); ok {
						tags = append(tags, tag)
					}
				}
			}
			mtime := float64(st.ModTime().Unix()) + float64(st.ModTime().Nanosecond())/1e9
			hash := str(record["sha256"])
			if hash == "" || record["mtime"] != mtime || record["size"] != float64(st.Size()) {
				r, e := inputs.Open(name)
				if e != nil {
					return out, e
				}
				h := sha256.New()
				_, e = io.Copy(h, r)
				r.Close()
				if e != nil {
					return out, e
				}
				hash = hex.EncodeToString(h.Sum(nil))
				changed = true
			}
			fresh[name] = Object{"sha256": hash, "size": st.Size(), "mtime": mtime, "tags": tags}
			out.Images = append(out.Images, ImageItem{name, hash, st.Size(), tags})
		}
		if changed || len(cache) != len(fresh) {
			if _, ok := meta["display_name"]; !ok {
				meta["display_name"] = name
			}
			if _, ok := meta["notes"]; !ok {
				meta["notes"] = ""
			}
			if _, ok := meta["created_at"]; !ok {
				meta["created_at"] = storage.Timestamp(time.Now())
			}
			meta["images"] = fresh
			b, e := json.MarshalIndent(meta, "", "  ")
			if e == nil {
				_ = writeFile(root, "manifest.json", b)
			}
		}
		out.Count = len(out.Images)
	}
	out.Display = str(meta["display_name"])
	if out.Display == "" {
		out.Display = name
	}
	out.Notes = str(meta["notes"])
	out.Created = nullable(str(meta["created_at"]))
	return out, nil
}
func (s *Suite) ListSets() ([]SetInfo, error) {
	entries, err := os.ReadDir(filepath.Join(s.Dir(), "sets"))
	out := []SetInfo{}
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !setName.MatchString(entry.Name()) {
			continue
		}
		item, e := s.GetSet(entry.Name())
		if e != nil {
			var problem storage.APIError
			if errors.As(e, &problem) && problem.Status == 404 {
				continue
			}
			return nil, e
		}
		out = append(out, item.SetInfo)
	}
	return out, nil
}
func writeFile(root *os.Root, name string, b []byte) error {
	f, err := os.CreateTemp(root.Name(), ".eval-*.tmp")
	if err != nil {
		return err
	}
	tmp := filepath.Base(f.Name())
	defer root.Remove(tmp)
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, name)
}
