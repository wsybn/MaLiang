// Package config reads the settings shared by the server and evaluation commands.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	ReplicateToken                                               string
	EvalExtraResultsDirs                                         []string
	OpenAIKey, AnthropicKey, GeminiKey, ReplicateKey             string
	OpenAIBaseURL, DeepSeekBaseURL                               string
	SnapshotTrustedImageOrigins                                  string
	Debug, Production, Reports                                   bool
	DebugDir, Assets, AssetBaseURL, EvalDir, LogsDir, DesignFile string
}

// Load searches for .env starting at the backend directory. Explicit process
// settings, including deliberately empty ones, take precedence over file values.
func Load(backendDir string) (Config, error) {
	root, err := filepath.Abs(backendDir)
	if err != nil {
		return Config{}, err
	}
	var values dotEnvBindings
	for dir := root; ; dir = filepath.Dir(dir) {
		entries, err := readDotEnv(filepath.Join(dir, ".env"))
		if err == nil {
			values = entries
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return Config{}, err
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	get := func(key, fallback string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		if value := values[key]; value != nil {
			return *value
		}
		return fallback
	}
	data := get("SCREENSHOT_TO_CODE_DATA_DIR", "")
	if data == "" {
		data = "~/.screenshot-to-code"
	}
	if first, rest, _ := strings.Cut(data, "/"); first == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Config{}, err
		}
		data = filepath.Join(home, rest)
	}
	logRoot, err := os.Getwd()
	if err != nil {
		return Config{}, err
	}
	reports := strings.ToLower(strings.TrimSpace(get("PROMPT_REPORTS_ENABLED", "")))
	return Config{
		OpenAIKey: get("OPENAI_API_KEY", ""), AnthropicKey: get("ANTHROPIC_API_KEY", ""), GeminiKey: get("GEMINI_API_KEY", ""), ReplicateKey: get("REPLICATE_API_KEY", ""),
		OpenAIBaseURL: get("OPENAI_BASE_URL", ""), DeepSeekBaseURL: get("DEEPSEEK_BASE_URL", ""),
		SnapshotTrustedImageOrigins: get("SNAPSHOT_TRUSTED_IMAGE_ORIGINS", ""),
		ReplicateToken:              get("REPLICATE_API_TOKEN", ""),
		EvalExtraResultsDirs:        filepath.SplitList(get("EVALS_EXTRA_RESULTS_DIRS", "")),
		Debug:                       get("IS_DEBUG_ENABLED", "") != "", DebugDir: get("DEBUG_DIR", ""), Production: get("IS_PROD", "") != "",
		Reports: reports == "true" || reports == "1" || reports == "yes" || reports == "on",
		Assets:  get("LOCAL_ASSET_DIR", filepath.Join(root, "local_assets")), AssetBaseURL: get("LOCAL_ASSET_BASE_URL", "http://127.0.0.1:7001"),
		EvalDir: get("EVALS_DIR", "./evals_data"), LogsDir: filepath.Join(get("LOGS_PATH", logRoot), "run_logs"), DesignFile: filepath.Join(data, "design-systems.json"),
	}, nil
}
