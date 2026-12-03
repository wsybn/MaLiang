package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"screenshot-to-code/backend/internal/codegen"
	"screenshot-to-code/backend/internal/config"
	"testing"
)

func fixture(t *testing.T, name string, dest any) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/parity/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, dest); err != nil {
		t.Fatal(err)
	}
}
func TestReferenceExtraction(t *testing.T) {
	var cases []struct {
		Name     string `json:"source_test"`
		Input    string
		Actual   string  `json:"python_output"`
		Expected *string `json:"go_expected"`
	}
	fixture(t, "html-extraction", &cases)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			want := c.Actual
			if c.Expected != nil {
				want = *c.Expected
			}
			if got := codegen.ExtractHTML(c.Input); got != want {
				t.Errorf("got %q; want %q", got, want)
			}
		})
	}
	if got := codegen.ExtractHTML("<file path=\"index.html\">\n<html>x</html>\n</file>"); got != "<html>x</html>" {
		t.Fatal(got)
	}
}
func TestReferenceModels(t *testing.T) {
	var rows []struct {
		Mode, Operation, URL, Error string
		Credentials                 int
		Models                      []string
	}
	fixture(t, "model-selection", &rows)
	for _, r := range rows {
		q := Request{Mode: r.Mode, Operation: r.Operation, OpenAIBase: r.URL}
		if r.Credentials&1 != 0 {
			q.OpenAIKey = "test"
		}
		if r.Credentials&2 != 0 {
			q.AnthropicKey = "test"
		}
		if r.Credentials&4 != 0 {
			q.GeminiKey = "test"
		}
		got, err := Select(q, config.Config{})
		if (err != nil) != (r.Error != "") || !reflect.DeepEqual(got, r.Models) {
			t.Fatalf("%+v: got %v, %v", r, got, err)
		}
	}
}
func TestReferencePrompts(t *testing.T) {
	var rows []struct {
		Input struct {
			Stack     string
			Mode      string `json:"input_mode"`
			Operation string `json:"generation_type"`
			Prompt    map[string]any
			History   []map[string]any
			File      File   `json:"file_state"`
			Generate  bool   `json:"image_generation_enabled"`
			Design    string `json:"design_system"`
		}
		Hashes []string `json:"message_sha256"`
	}
	fixture(t, "prompt-messages", &rows)
	for _, r := range rows {
		in := r.Input
		q := Request{Stack: in.Stack, Mode: in.Mode, Operation: in.Operation, Prompt: parseTurn(in.Prompt), File: in.File, GenerateImages: in.Generate, Design: in.Design}
		for _, h := range in.History {
			q.History = append(q.History, parseTurn(h))
		}
		msgs, err := BuildPrompt(q)
		if err != nil || len(msgs) != len(r.Hashes) {
			t.Fatalf("%s %s: %v", q.Stack, q.Mode, err)
		}
		for i, m := range msgs {
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err = json.Unmarshal(b, &fields); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			if err = enc.Encode(fields); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
			if hex.EncodeToString(sum[:]) != r.Hashes[i] {
				t.Fatalf("prompt changed: %s %s %s, message %d", q.Stack, q.Mode, q.Operation, i)
			}
		}
	}
}
