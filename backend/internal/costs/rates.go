package costs

var rates = map[string]Rates{
	"deepseek-flash":         {0.3, 1.2, 0.006, 0.0},
	"gpt-5.4-mini":           {0.75, 4.5, 0.075, 0.0},
	"gpt-5.4-2026-03-05":     {2.5, 15.0, 0.25, 0.0},
	"gpt-5.5":                {5.0, 30.0, 0.5, 0.0},
	"gpt-5.6-sol":            {4.0, 20.0, 0.4, 0.0},
	"gpt-5.6-terra":          {2.0, 12.0, 0.2, 0.0},
	"gpt-6.1-sol":            {2.0, 10.0, 0.1, 0.0},
	"claude-sonnet-4-6":      {3.0, 15.0, 0.3, 3.75},
	"claude-opus-5-5":        {4.0, 20.0, 0.2, 5.0},
	"claude-opus-5":          {5.0, 25.0, 0.5, 6.25},
	"claude-opus-4-8":        {5.0, 25.0, 0.5, 6.25},
	"claude-fable-5":         {10.0, 50.0, 1.0, 12.5},
	"gemini-3-flash-preview": {0.5, 3.0, 0.05, 0.0},
	"gemini-3-pro-preview":   {2.0, 12.0, 0.2, 0.0},
	"gemini-3.1-pro-preview": {2.0, 12.0, 0.2, 0.0},
	"gemini-3.5-flash":       {1.5, 9.0, 0.15, 0.0},
	"gemini-3.6-flash":       {1.5, 7.5, 0.15, 0.0},
}
