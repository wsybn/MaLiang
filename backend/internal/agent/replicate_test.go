package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/providers"
	"strings"
	"sync"
	"testing"
)

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestImageToolsWithProviderReplay(t *testing.T) {
	store := assets.NewStore(t.TempDir(), "http://127.0.0.1:7011")
	saved, e := store.Save([]byte("source"), "image/png")
	if e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	inputs := []Object{}
	client := &http.Client{Transport: imageTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer settings-key" {
			return nil, fmt.Errorf("wrong provider key")
		}
		var reply Object
		if req.Method == "POST" {
			var body Object
			if e := json.NewDecoder(req.Body).Decode(&body); e != nil {
				return nil, e
			}
			input := body["input"].(Object)
			mu.Lock()
			inputs = append(inputs, input)
			mu.Unlock()
			id := "removed"
			if s, ok := input["prompt"].(string); ok {
				id = s
			}
			reply = Object{"id": id}
		} else {
			id := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
			if id == "fail" {
				reply = Object{"status": "failed"}
			} else {
				reply = Object{"status": "succeeded", "output": "https://img.test/" + url.PathEscape(id) + ".png"}
			}
		}
		raw, _ := json.Marshal(reply)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: http.Header{}}, nil
	})}
	box := Toolbox{GenerateImages: true, Replicate: assets.Replicate{Key: "settings-key", Client: client}, Store: store}
	exec := func(name string, args Object) providers.Result {
		return box.Execute(context.Background(), providers.Call{Name: name, Arguments: args})
	}
	gen := exec("generate_images", Object{"prompts": []any{"first", "second", "first"}})
	if !gen.OK || len(gen.Media) != 2 || gen.Media[0].URL != "https://img.test/first.png" || gen.Media[1].URL != "https://img.test/second.png" {
		t.Fatal(gen)
	}
	res := exec("remove_backgrounds", Object{"image_urls": []any{saved.URL}})
	if !res.OK || len(res.Media) != 1 || inputs[len(inputs)-1]["image"] != assets.DataURL([]byte("source"), "image/png") {
		t.Fatal(res)
	}
	edit := exec("edit_images", Object{"edits": []any{Object{"prompt": "first", "image_urls": []any{saved.URL, "https://a.test/ref"}}, Object{"prompt": "fail", "image_urls": []any{"https://a.test/2"}}}})
	rows := edit.Summary["images"].([]Object)
	if !edit.OK || len(edit.Media) != 1 || len(rows) != 2 || rows[0]["prompt"] != "first" || rows[1]["status"] != "error" || rows[0]["image_urls"].([]string)[0] != saved.URL {
		t.Fatal(edit)
	}
}
