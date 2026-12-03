package generation

const enabledImagePolicy = "Image generation is enabled for this request. Use generate_images for missing assets when needed."
const disabledImagePolicy = "Image generation is disabled for this request. Do not call generate_images. Use provided media, CSS effects, or placeholder URLs (https://placehold.co)."

var videoVariantModels = []string{"gemini-3-flash-preview (minimal thinking)", "gemini-3.1-pro-preview (high thinking)"}
var allKeysModelsDefault = []string{"claude-opus-5-5 (medium effort)", "gemini-3-flash-preview (high thinking)", "claude-opus-5-5 (xhigh effort)", "gpt-6.1-sol (high thinking)"}
var allKeysModelsTextCreate = []string{"gemini-3-flash-preview (minimal thinking)", "gpt-5.6-sol (high thinking)", "claude-opus-5 (high effort)", "gemini-3.1-pro-preview (low thinking)"}
var allKeysModelsUpdate = []string{"gemini-3-flash-preview (minimal thinking)", "gpt-6.1-sol (low thinking)"}
var geminiAnthropicModels = []string{"gemini-3-flash-preview (minimal thinking)", "gemini-3.1-pro-preview (low thinking)", "claude-opus-4-8 (medium effort)", "gemini-3-flash-preview (high thinking)", "gemini-3.1-pro-preview (high thinking)"}
var geminiOpenaiModels = []string{"gemini-3-flash-preview (minimal thinking)", "gemini-3.1-pro-preview (low thinking)", "gpt-5.5 (high thinking)", "gpt-5.5 (low thinking)"}
var openaiAnthropicModels = []string{"claude-opus-4-8 (medium effort)", "gpt-5.5 (high thinking)", "gpt-5.5 (low thinking)"}
var geminiOnlyModels = []string{"gemini-3-flash-preview (minimal thinking)", "gemini-3.1-pro-preview (low thinking)", "gemini-3-flash-preview (high thinking)", "gemini-3.1-pro-preview (high thinking)"}
var anthropicOnlyModels = []string{"claude-opus-4-8 (medium effort)", "claude-sonnet-4-6"}
var openaiOnlyModels = []string{"gpt-5.5 (high thinking)", "gpt-5.5 (low thinking)"}
