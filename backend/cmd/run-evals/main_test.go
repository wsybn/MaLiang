package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, "No stack was provided"}, {[]string{"--model", "deepseek-flash"}, "No stack was provided"}, {[]string{"--stack", "html_tailwind"}, "No model was provided"}, {[]string{"--stack", "html_css", "--model", "nonexistent"}, "not a valid Llm"}} {
		var out bytes.Buffer
		err := run(context.Background(), tc.args, &out, &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v", tc.args, err)
		}
	}
}
func TestFlagsRunBatch(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("EVALS_DIR", root)
	t.Setenv("SNAPSHOT_TRUSTED_IMAGE_ORIGINS", "")
	if err := os.Mkdir(filepath.Join(root, "inputs"), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"--stack", "html_css", "--model", "deepseek-flash"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	dirs, err := os.ReadDir(filepath.Join(root, "results"))
	if err != nil || len(dirs) != 1 || !strings.HasSuffix(dirs[0].Name(), "_deepseek-flash_html_css") {
		t.Fatalf("output directory: %v, %v", dirs, err)
	}
}
