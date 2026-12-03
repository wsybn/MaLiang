package model

type Spec struct{ Name, Provider, APIName, Effort string }

var All = []Spec{
	{"deepseek-flash", "openai", "deepseek-flash", "none"},
	{"gpt-5.4-mini (low thinking)", "openai", "gpt-5.4-mini", "low"},
	{"gpt-5.4-2026-03-05 (no thinking)", "openai", "gpt-5.4-2026-03-05", "none"},
	{"gpt-5.4-2026-03-05 (low thinking)", "openai", "gpt-5.4-2026-03-05", "low"},
	{"gpt-5.4-2026-03-05 (medium thinking)", "openai", "gpt-5.4-2026-03-05", "medium"},
	{"gpt-5.4-2026-03-05 (high thinking)", "openai", "gpt-5.4-2026-03-05", "high"},
	{"gpt-5.4-2026-03-05 (xhigh thinking)", "openai", "gpt-5.4-2026-03-05", "xhigh"},
	{"gpt-5.5 (no thinking)", "openai", "gpt-5.5", "none"},
	{"gpt-5.5 (low thinking)", "openai", "gpt-5.5", "low"},
	{"gpt-5.5 (medium thinking)", "openai", "gpt-5.5", "medium"},
	{"gpt-5.5 (high thinking)", "openai", "gpt-5.5", "high"},
	{"gpt-5.5 (xhigh thinking)", "openai", "gpt-5.5", "xhigh"},
	{"gpt-5.6-sol (no thinking)", "openai", "gpt-5.6-sol", "none"},
	{"gpt-5.6-sol (low thinking)", "openai", "gpt-5.6-sol", "low"},
	{"gpt-5.6-sol (medium thinking)", "openai", "gpt-5.6-sol", "medium"},
	{"gpt-5.6-sol (high thinking)", "openai", "gpt-5.6-sol", "high"},
	{"gpt-5.6-sol (xhigh thinking)", "openai", "gpt-5.6-sol", "xhigh"},
	{"gpt-5.6-sol (max thinking)", "openai", "gpt-5.6-sol", "max"},
	{"gpt-5.6-terra (low thinking)", "openai", "gpt-5.6-terra", "low"},
	{"gpt-6.1-sol (low thinking)", "openai", "gpt-6.1-sol", "low"},
	{"gpt-6.1-sol (medium thinking)", "openai", "gpt-6.1-sol", "medium"},
	{"gpt-6.1-sol (high thinking)", "openai", "gpt-6.1-sol", "high"},
	{"gpt-6.1-sol (xhigh thinking)", "openai", "gpt-6.1-sol", "xhigh"},
	{"gpt-6.1-sol (max thinking)", "openai", "gpt-6.1-sol", "max"},
	{"claude-sonnet-4-6", "anthropic", "claude-sonnet-4-6", "high"},
	{"claude-opus-5-5 (low effort)", "anthropic", "claude-opus-5-5", "low"},
	{"claude-opus-5-5 (medium effort)", "anthropic", "claude-opus-5-5", "medium"},
	{"claude-opus-5-5 (high effort)", "anthropic", "claude-opus-5-5", "high"},
	{"claude-opus-5-5 (xhigh effort)", "anthropic", "claude-opus-5-5", "xhigh"},
	{"claude-opus-5-5 (max effort)", "anthropic", "claude-opus-5-5", "max"},
	{"claude-opus-5 (low effort)", "anthropic", "claude-opus-5", "low"},
	{"claude-opus-5 (medium effort)", "anthropic", "claude-opus-5", "medium"},
	{"claude-opus-5 (high effort)", "anthropic", "claude-opus-5", "high"},
	{"claude-opus-5 (xhigh effort)", "anthropic", "claude-opus-5", "xhigh"},
	{"claude-opus-5 (max effort)", "anthropic", "claude-opus-5", "max"},
	{"claude-opus-4-8 (low effort)", "anthropic", "claude-opus-4-8", "low"},
	{"claude-opus-4-8 (medium effort)", "anthropic", "claude-opus-4-8", "medium"},
	{"claude-opus-4-8 (high effort)", "anthropic", "claude-opus-4-8", "high"},
	{"claude-opus-4-8 (xhigh effort)", "anthropic", "claude-opus-4-8", "xhigh"},
	{"claude-opus-4-8 (max effort)", "anthropic", "claude-opus-4-8", "max"},
	{"claude-fable-5 (low effort)", "anthropic", "claude-fable-5", "low"},
	{"claude-fable-5 (medium effort)", "anthropic", "claude-fable-5", "medium"},
	{"claude-fable-5 (high effort)", "anthropic", "claude-fable-5", "high"},
	{"claude-fable-5 (xhigh effort)", "anthropic", "claude-fable-5", "xhigh"},
	{"claude-fable-5 (max effort)", "anthropic", "claude-fable-5", "max"},
	{"gemini-3-flash-preview (high thinking)", "gemini", "gemini-3-flash-preview", "high"},
	{"gemini-3-flash-preview (minimal thinking)", "gemini", "gemini-3-flash-preview", "minimal"},
	{"gemini-3.1-pro-preview (high thinking)", "gemini", "gemini-3.1-pro-preview", "high"},
	{"gemini-3.1-pro-preview (medium thinking)", "gemini", "gemini-3.1-pro-preview", "medium"},
	{"gemini-3.1-pro-preview (low thinking)", "gemini", "gemini-3.1-pro-preview", "low"},
	{"gemini-3.5-flash (high thinking)", "gemini", "gemini-3.5-flash", "high"},
	{"gemini-3.5-flash (medium thinking)", "gemini", "gemini-3.5-flash", "medium"},
	{"gemini-3.5-flash (low thinking)", "gemini", "gemini-3.5-flash", "low"},
	{"gemini-3.5-flash (minimal thinking)", "gemini", "gemini-3.5-flash", "minimal"},
	{"gemini-3.6-flash (high thinking)", "gemini", "gemini-3.6-flash", "high"},
	{"gemini-3.6-flash (medium thinking)", "gemini", "gemini-3.6-flash", "medium"},
	{"gemini-3.6-flash (low thinking)", "gemini", "gemini-3.6-flash", "low"},
	{"gemini-3.6-flash (minimal thinking)", "gemini", "gemini-3.6-flash", "minimal"},
}

func Lookup(name string) (Spec, bool) {
	for _, m := range All {
		if m.Name == name {
			return m, true
		}
	}
	return Spec{}, false
}
