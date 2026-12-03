package evals

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/assets"
	"sort"
	"strings"
)

type Folder struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Modified float64 `json:"modified_time"`
}
type Output struct {
	Input   string   `json:"input"`
	Outputs []string `json:"outputs"`
}

func (s *Suite) roots() []string {
	roots := []string{filepath.Join(s.Dir(), "results")}
	for _, p := range s.Generation.DB.Config.EvalExtraResultsDirs {
		if p != "" {
			roots = append(roots, p)
		}
	}
	return roots
}
func (s *Suite) resultFolder(name string) (*os.Root, error) {
	if name == "" {
		return nil, fail(400, "Folder path is required")
	}
	requested, e := filepath.Abs(name)
	if e != nil {
		return nil, fail(400, "Invalid eval directory")
	}
	for _, p := range s.roots() {
		base, e := filepath.Abs(p)
		if e != nil {
			continue
		}
		relative, e := filepath.Rel(base, requested)
		if e != nil || !filepath.IsLocal(relative) {
			continue
		}
		root, e := os.OpenRoot(base)
		if e != nil {
			continue
		}
		folder, e := root.OpenRoot(relative)
		root.Close()
		if e == nil {
			return folder, nil
		}
	}
	return nil, fail(404, "Folder not found: "+name)
}
func (s *Suite) Folders() ([]Folder, error) {
	out := []Folder{}
	seen := map[string]bool{}
	var firstErr error
	for i, p := range s.roots() {
		root, e := os.OpenRoot(p)
		if e != nil {
			if i == 0 {
				firstErr = e
			}
			continue
		}
		entries, e := fs.ReadDir(root.FS(), ".")
		if e != nil {
			root.Close()
			return nil, e
		}
		add := func(name string, st os.FileInfo) {
			path := filepath.Join(p, name)
			if name == "." {
				path = p
			}
			abs, _ := filepath.Abs(path)
			if seen[abs] {
				return
			}
			seen[abs] = true
			out = append(out, Folder{filepath.Base(path), path, float64(st.ModTime().Unix()) + float64(st.ModTime().Nanosecond())/1e9})
		}
		hasHTML := false
		for _, v := range entries {
			if strings.HasPrefix(v.Name(), ".") {
				continue
			}
			st, e := root.Stat(v.Name())
			if e != nil {
				continue
			}
			if st.IsDir() {
				add(v.Name(), st)
			} else if st.Mode().IsRegular() && strings.HasSuffix(v.Name(), ".html") {
				hasHTML = true
			}
		}
		if i > 0 && hasHTML {
			if st, e := root.Stat("."); e == nil {
				add(".", st)
			}
		}
		root.Close()
	}
	if firstErr != nil && len(out) == 0 {
		return nil, fail(500, "Error reading output folders: "+firstErr.Error())
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Modified > out[j].Modified })
	return out, nil
}
func (s *Suite) Inputs() ([]Object, error) {
	dir := filepath.Join(s.Dir(), "inputs")
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, fail(500, "Error reading input files: "+e.Error())
	}
	files := []Object{}
	for _, f := range entries {
		if strings.HasSuffix(f.Name(), ".png") && f.Type().IsRegular() {
			files = append(files, Object{"name": f.Name(), "path": filepath.Join(dir, f.Name())})
		}
	}
	return files, nil
}

const transparentPixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

func (s *Suite) Outputs(dirs []string, best bool) ([]Output, error) {
	if len(dirs) == 0 {
		return nil, fail(500, "Internal Server Error")
	}
	type files struct {
		root  *os.Root
		names []string
	}
	groups := []files{}
	defer func() {
		for _, g := range groups {
			g.root.Close()
		}
	}()
	for _, dir := range dirs {
		r, e := s.resultFolder(dir)
		if e != nil {
			return nil, e
		}
		groups = append(groups, files{root: r})
		entries, e := fs.ReadDir(r.FS(), ".")
		if e != nil {
			return nil, e
		}
		for _, f := range entries {
			if strings.HasSuffix(f.Name(), ".html") {
				st, e := r.Stat(f.Name())
				if e == nil && st.Mode().IsRegular() {
					last := &groups[len(groups)-1]
					last.names = append(last.names, f.Name())
				}
			}
		}
	}
	inputRoot, _ := os.OpenRoot(filepath.Join(s.Dir(), "inputs"))
	if inputRoot != nil {
		defer inputRoot.Close()
	}
	outputs := []Output{}
	seen := map[string]bool{}
	for _, name := range groups[0].names {
		base := strings.TrimSuffix(name, ".html")
		if i := strings.LastIndexByte(name, '_'); i >= 0 {
			base = name[:i]
		}
		if seen[base] {
			continue
		}
		seen[base] = true
		raw := transparentPixel
		var img []byte
		var err error = fs.ErrNotExist
		if inputRoot != nil {
			img, err = inputRoot.ReadFile(base + ".png")
		}
		if err == nil {
			raw = assets.DataURL(img, "image/png")
		} else if !best {
			continue
		}
		matches := []string{}
		for _, g := range groups {
			for _, f := range g.names {
				if strings.HasPrefix(f, base) {
					b, e := g.root.ReadFile(f)
					if e != nil {
						return nil, fmt.Errorf("Error processing evals: %w", e)
					}
					html := string(b)
					if best && html == "" {
						html = "<html><body>Output not found</body></html>"
					}
					matches = append(matches, html)
					break
				}
			}
		}
		if len(matches) == len(groups) {
			outputs = append(outputs, Output{raw, matches})
		}
	}
	return outputs, nil
}
