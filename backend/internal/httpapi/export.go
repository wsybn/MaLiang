package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/codegen"
)

var cssURL = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"]*))\s*\)`)
var scriptURL = regexp.MustCompile(`https?://[^\s'"<>\\)]+`)
var extensionByType = map[string]string{"image/apng": "apng", "image/avif": "avif", "image/gif": "gif", "image/jpeg": "jpg", "image/jpg": "jpg", "image/png": "png", "image/svg+xml": "svg", "image/webp": "webp"}

func exportExt(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "bin"
	}
	if u.Scheme == "data" {
		m, _, _ := strings.Cut(u.Opaque, ";")
		m, _, _ = strings.Cut(m, ",")
		if ext := extensionByType[strings.ToLower(m)]; ext != "" {
			return ext
		}
		return "bin"
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
	if slices.Contains([]string{"apng", "avif", "gif", "jpeg", "jpg", "png", "svg", "webp"}, ext) {
		return ext
	}
	return "bin"
}
func mapCSS(css string, fn func(string) string) string {
	return cssURL.ReplaceAllStringFunc(css, func(match string) string {
		groups := cssURL.FindStringSubmatch(match)
		for i := 1; i < len(groups); i++ {
			if raw := strings.TrimSpace(groups[i]); raw != "" {
				v := fn(raw)
				if raw == v {
					return match
				}
				quote := ""
				switch i {
				case 1:
					quote = "\""
				case 2:
					quote = "'"
				}
				return "url(" + quote + v + quote + ")"
			}
		}
		return match
	})
}
func mapSrcset(s string, fn func(string) string) string {
	parts := strings.Split(s, ",")
	for i, item := range parts {
		t := strings.Fields(item)
		if len(t) > 0 {
			v := fn(t[0])
			if v != t[0] {
				t[0] = v
				parts[i] = strings.Join(t, " ")
			}
		}
	}
	return strings.Join(parts, ", ")
}
func elementAttrs(n *html.Node, fn func(string) string, srcset bool) {
	for i := range n.Attr {
		a := &n.Attr[i]
		switch a.Key {
		case "src", "href", "xlink:href":
			a.Val = fn(a.Val)
		case "srcset":
			if srcset {
				a.Val = mapSrcset(a.Val, fn)
			} else {
				for _, part := range strings.Split(a.Val, ",") {
					if fields := strings.Fields(part); len(fields) > 0 {
						fn(fields[0])
					}
				}
			}
		}
	}
}
func matchesImage(n *html.Node) bool {
	for _, a := range n.Attr {
		switch n.Data {
		case "img":
			if a.Key == "src" || a.Key == "srcset" {
				return true
			}
		case "source":
			if a.Key == "srcset" {
				return true
			}
		case "image":
			if a.Key == "href" || a.Key == "xlink:href" {
				return true
			}
		case "link":
			if a.Key == "rel" && (a.Val == "apple-touch-icon" || slices.Contains(strings.Fields(a.Val), "icon")) {
				return true
			}
		}
	}
	return false
}

type exportDoc struct {
	root     *html.Node
	elements []*html.Node
	urls     []string
}

// The Python exporter uses html.parser, which preserves fragments without
// introducing the html, head and body elements an HTML5 browser would insert.
func exportTree(code string) (*html.Node, error) {
	root := &html.Node{Type: html.DocumentNode}
	parent := root
	tokens := html.NewTokenizer(strings.NewReader(code))
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if err := tokens.Err(); err != io.EOF {
				return nil, err
			}
			return root, nil
		}
		tok := tokens.Token()
		switch kind {
		case html.TextToken:
			parent.AppendChild(&html.Node{Type: html.TextNode, Data: tok.Data})
		case html.CommentToken:
			parent.AppendChild(&html.Node{Type: html.CommentNode, Data: tok.Data})
		case html.DoctypeToken:
			parent.AppendChild(&html.Node{Type: html.DoctypeNode, Data: tok.Data})
		case html.StartTagToken, html.SelfClosingTagToken:
			n := &html.Node{Type: html.ElementNode, Data: tok.Data, DataAtom: tok.DataAtom, Attr: tok.Attr}
			parent.AppendChild(n)
			switch tok.Data {
			case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
			default:
				if kind == html.StartTagToken {
					parent = n
				}
			}
		case html.EndTagToken:
			for n := parent; n != root; n = n.Parent {
				if n.Data == tok.Data {
					parent = n.Parent
					break
				}
			}
		}
	}
}
func parseExport(code string) (exportDoc, error) {
	root, err := exportTree(codegen.NormalizeBabel(code))
	if err != nil {
		return exportDoc{}, err
	}
	doc := exportDoc{root: root}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode {
			doc.elements = append(doc.elements, n)
		}
	}
	seen := map[string]bool{}
	add := func(raw string) string {
		v := strings.TrimSpace(raw)
		if v == "" || len(doc.urls) >= 50 || seen[v] || strings.HasPrefix(v, "#") {
			return raw
		}
		u, err := url.Parse(v)
		if err != nil {
			return raw
		}
		switch u.Scheme {
		case "", "http", "https":
		case "data":
			if !strings.HasPrefix(strings.ToLower(v), "data:image/") {
				return raw
			}
		default:
			return raw
		}
		seen[v] = true
		doc.urls = append(doc.urls, v)
		return raw
	}
	for _, n := range doc.elements {
		if matchesImage(n) {
			elementAttrs(n, add, false)
		}
	}
	for _, n := range doc.elements {
		if n.Data == "style" && n.FirstChild != nil {
			mapCSS(n.FirstChild.Data, add)
		}
	}
	for _, n := range doc.elements {
		for _, a := range n.Attr {
			if a.Key == "style" {
				mapCSS(a.Val, add)
			}
		}
	}
	for _, n := range doc.elements {
		if n.Data == "script" && n.FirstChild != nil {
			for _, s := range scriptURL.FindAllString(n.FirstChild.Data, -1) {
				raw := strings.TrimRight(s, ".,;:")
				u, err := url.Parse(raw)
				if err == nil && (u.Hostname() == "replicate.delivery" || exportExt(raw) != "bin") {
					add(raw)
				}
			}
		}
	}
	return doc, nil
}

type zipAsset struct {
	Name string
	Data []byte
}

func fetchExport(ctx context.Context, client *http.Client, raw, base string, index int) (file zipAsset) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	ext := exportExt(raw)
	var content []byte
	if u.Scheme == "data" {
		head, body, ok := strings.Cut(raw, ",")
		if !ok || !strings.HasPrefix(strings.ToLower(head), "data:image/") {
			return
		}
		if strings.Contains(strings.ToLower(head), ";base64") {
			if len(body) > base64.StdEncoding.EncodedLen(assets.MaxBytes) {
				return
			}
			content, err = base64.StdEncoding.DecodeString(body)
		} else {
			var decoded string
			decoded, err = url.PathUnescape(body)
			content = []byte(decoded)
		}
	} else {
		if !u.IsAbs() {
			if base != "" {
				b, e := url.Parse(base)
				if e != nil {
					return
				}
				u = b.ResolveReference(u)
			} else if u.Host != "" {
				u.Scheme = "https"
			} else {
				return
			}
		}
		var ct string
		content, ct, err = assets.Download(ctx, client, u.String())
		if err != nil {
			return
		}
		if ext == "bin" {
			kind := strings.ToLower(strings.Split(ct, ";")[0])
			if kind != "" && !strings.HasPrefix(kind, "image/") {
				return
			}
			if v := extensionByType[kind]; v != "" {
				ext = v
			}
		}
	}
	if err != nil || len(content) > assets.MaxBytes {
		return
	}
	return zipAsset{fmt.Sprintf("assets/image-%d.%s", index+1, ext), content}
}
func (doc exportDoc) archive(ctx context.Context, client *http.Client, base string) ([]byte, error) {
	files := make([]zipAsset, len(doc.urls))
	var tasks sync.WaitGroup
	for i, raw := range doc.urls {
		tasks.Go(func() { files[i] = fetchExport(ctx, client, raw, base, i) })
	}
	tasks.Wait()
	replacements := map[string]string{}
	for i, f := range files {
		if f.Name != "" {
			replacements[doc.urls[i]] = f.Name
		}
	}
	replace := func(raw string) string {
		if s, ok := replacements[strings.TrimSpace(raw)]; ok {
			return s
		}
		return raw
	}
	if len(replacements) > 0 {
		for _, n := range doc.elements {
			if matchesImage(n) {
				elementAttrs(n, replace, true)
			}
			if n.Data == "style" && n.FirstChild != nil {
				n.FirstChild.Data = mapCSS(n.FirstChild.Data, replace)
			}
			for i := range n.Attr {
				if n.Attr[i].Key == "style" {
					n.Attr[i].Val = mapCSS(n.Attr[i].Val, replace)
				}
			}
		}
	}
	var rendered bytes.Buffer
	if err := html.Render(&rendered, doc.root); err != nil {
		return nil, err
	}
	code := rendered.String()
	for i, raw := range doc.urls {
		if f := files[i]; f.Name != "" {
			code = strings.ReplaceAll(code, raw, f.Name)
			code = strings.ReplaceAll(code, strings.ReplaceAll(raw, "/", "\\/"), f.Name)
		}
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	entry, err := z.Create("index.html")
	if err != nil {
		return nil, err
	}
	if _, err = io.WriteString(entry, code); err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Name == "" {
			continue
		}
		entry, err = z.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err = entry.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
func registerExport(mux *http.ServeMux) {
	client := assets.PublicClient(20 * time.Second)
	mux.HandleFunc("POST /api/export", func(w http.ResponseWriter, r *http.Request) {
		data, ok := bodyStrings(w, r, "code", "baseUrl?")
		if !ok {
			return
		}
		base := ""
		if b := data["baseUrl"]; b != nil {
			base = *b
		}
		doc, err := parseExport(*data["code"])
		if err != nil {
			Detail(w, 500, err.Error())
			return
		}
		buf, err := doc.archive(r.Context(), client, base)
		if err != nil {
			Detail(w, 500, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="screenshot-to-code-export.zip"`)
		w.Write(buf)
	})
}
