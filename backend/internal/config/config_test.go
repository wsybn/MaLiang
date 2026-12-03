package config

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadInterpolatedDataDir(t *testing.T) {
	const key = "SCREENSHOT_TO_CODE_DATA_DIR"
	for _, k := range []string{key, "STC_TEST_EARLIER", "STC_TEST_LATER", "STC_TEST_MISSING"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	home := filepath.ToSlash(filepath.Join(root, "legacy"))
	t.Setenv("HOME", home)
	t.Setenv("STC_TEST_EMPTY", "")
	t.Setenv("STC_TEST_LITERAL", "${HOME}")
	for _, tc := range []struct{ name, bindings, value, want string }{
		{"process home", "", "${HOME}/stc-data", home + "/stc-data"},
		{"legacy colon line before a valid setting", "MIGRATION_NOTE: legacy\nSTC_TEST_EARLIER=./existing\n", "${STC_TEST_EARLIER}", "./existing"},
		{"invalid declaration leaves reference missing", "STC_TEST_MISSING invalid\n", "${STC_TEST_MISSING:-fallback}", "fallback"},
		{"process overrides file", "HOME=other\n", "'${HOME}/stc-data'", home + "/stc-data"},
		{"file order and quotes", "export STC_TEST_EARLIER=\"${HOME}/early\" # comment\n", "${STC_TEST_EARLIER}/${STC_TEST_LATER:-fallback}", home + "/early/fallback"},
		{"explicit empty overrides file and default", "STC_TEST_EMPTY=other\n", "'prefix${STC_TEST_EMPTY:-fallback}'", "prefix"},
		{"missing", "", "prefix${STC_TEST_MISSING}", "prefix"},
		{"one expansion only", "", "${STC_TEST_LITERAL}/$HOME", "${HOME}/$HOME"},
		{"space before comment", "", "data # history", "data"},
		{"tab before comment", "", "data\t# history", "data"},
		{"space before hash directory", "", " #archive # history", "#archive"},
		{"nonbreaking space before hash directory", "", "\u00a0#archive # history", "#archive"},
		{"nonbreaking space before quoted directory", "", "\u00a0'#archive #1' # history", "#archive #1"},
		{"separator ends at newline", "STC_TEST_EARLIER=\u00a0\n", "${STC_TEST_EARLIER}#archive", "#archive"},
		{"nonbreaking space before comment", "", "${HOME}/data\u00a0# history", home + "/data"},
		{"mixed Unicode whitespace before comment", "", "data\u2003\u0085\x1c# history", "data"},
		{"adjacent hash in directory", "", "data#history", "data#history"},
		{"nonbreaking space inside directory", "", "data\u00a0archive", "data\u00a0archive"},
		{"single quoted hash in directory", "", "'data\u00a0# history'", "data\u00a0# history"},
		{"double quoted hash in directory", "", "\"data\u00a0# history\"", "data\u00a0# history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			contents := tc.bindings + key + "=" + tc.value + "\nSTC_TEST_LATER=late\n"
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(tc.want, "design-systems.json"); cfg.DesignFile != want {
				t.Errorf("DesignFile = %q, want %q", cfg.DesignFile, want)
			}
			if _, exists := os.LookupEnv("STC_TEST_LATER"); exists {
				t.Fatal("reading .env changed the process environment")
			}
		})
	}
}

func TestDotEnvSkipsMalformedBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	data := "MIGRATION_NOTE: legacy\nsaved=original\nsaved='bad\nvalue' trailing\n" +
		"discard='unterminated\nlater=ok\n=bad"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var warnings bytes.Buffer
	writer := log.Writer()
	log.SetOutput(&warnings)
	t.Cleanup(func() { log.SetOutput(writer) })

	values, err := readDotEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 2 {
		t.Fatalf("got %d bindings, want only saved and later", len(values))
	}
	for key, want := range map[string]string{"saved": "original", "later": "ok"} {
		if value := values[key]; value == nil || *value != want {
			t.Errorf("expected %s = %q", key, want)
		}
	}
	for _, line := range []int{1, 3, 5, 7} {
		if !strings.Contains(warnings.String(), fmt.Sprintf("%s:%d:", path, line)) {
			t.Errorf("missing warning for line %d in %q", line, warnings.String())
		}
	}
}

func TestLoadPropagatesDotEnvReadError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != path {
		t.Fatalf("expected a read error for %s, got %v", path, err)
	}
}

func TestDotEnvPreservesQuotedValues(t *testing.T) {
	t.Setenv("STC_TEST_LABEL", "example")
	path := filepath.Join(t.TempDir(), ".env")
	data := "# header\r\nexport 'value'=\"${STC_TEST_LABEL}\r\nline\\t# tag\" # outside\r\n" +
		"single='it\\'s ${STC_TEST_LABEL}'\nraw=a#b # outside\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	values, err := readDotEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"value": "example\nline\t# tag", "single": "it's example", "raw": "a#b"} {
		if value := values[key]; value == nil || *value != want {
			t.Errorf("parsed %s incorrectly; expected %q", key, want)
		}
	}
}

func TestLoadDataDir(t *testing.T) {
	const dataKey = "SCREENSHOT_TO_CODE_DATA_DIR"
	homeKey := "HOME"
	switch runtime.GOOS {
	case "windows":
		homeKey = "USERPROFILE"
	case "plan9":
		homeKey = "home"
	}
	for _, key := range []string{dataKey, homeKey} {
		t.Setenv(key, "") // Restore the original environment after all subtests.
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	home := filepath.Join(root, "home")
	defaultDir := filepath.Join(home, ".screenshot-to-code")
	absolute := filepath.Join(root, "data")
	relative := filepath.Join("relative", "data")
	empty := ""

	tests := []struct {
		name       string
		processDir *string
		dotEnvDir  string
		withHome   bool
		wantDir    string
	}{
		{name: "absolute path from environment without home", processDir: &absolute, wantDir: absolute},
		{name: "relative path from environment without home", processDir: &relative, wantDir: relative},
		{name: "absolute path from dotenv without home", dotEnvDir: absolute, wantDir: absolute},
		{name: "relative path from dotenv without home", dotEnvDir: relative, wantDir: relative},
		{name: "environment overrides dotenv", processDir: &relative, dotEnvDir: absolute, wantDir: relative},
		{name: "empty environment overrides dotenv", processDir: &empty, dotEnvDir: absolute, withHome: true, wantDir: defaultDir},
		{name: "default uses home", withHome: true, wantDir: defaultDir},
		{name: "tilde uses home", dotEnvDir: "~", withHome: true, wantDir: home},
		{name: "tilde with subdirectory", dotEnvDir: "~/designs", withHome: true, wantDir: filepath.Join(home, "designs")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.processDir != nil {
				t.Setenv(dataKey, *tc.processDir)
			}
			if tc.withHome {
				t.Setenv(homeKey, home)
			}
			backendDir := t.TempDir()
			var contents string
			if tc.dotEnvDir != "" {
				contents = dataKey + "='" + filepath.ToSlash(tc.dotEnvDir) + "'\n"
			}
			if err := os.WriteFile(filepath.Join(backendDir, ".env"), []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}

			cfg, err := Load(backendDir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if want := filepath.Join(tc.wantDir, "design-systems.json"); cfg.DesignFile != want {
				t.Errorf("DesignFile = %q, want %q", cfg.DesignFile, want)
			}
		})
	}
}
