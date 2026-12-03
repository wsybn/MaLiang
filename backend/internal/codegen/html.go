package codegen

import (
	"regexp"
	"strings"
)

var (
	fileTag       = regexp.MustCompile(`(?is)<file\s+path="[^"]+">\s*(.*?)\s*</file>`)
	markdownStart = regexp.MustCompile("(?m)^```html?\\s*\\n?")
	markdownEnd   = regexp.MustCompile("(?m)\\n?```\\s*$")
	docType       = regexp.MustCompile(`(?is)(<!DOCTYPE\s+html[^>]*>.*?<html.*?>.*?</html>)`)
	htmlTag       = regexp.MustCompile(`(?s)(<html.*?>.*?</html>)`)
	babelCDN      = regexp.MustCompile(`https?://(?:unpkg\.com|cdn\.jsdelivr\.net/npm)/@babel/standalone(?:@[0-9.]+)?/babel(?:\.min)?\.js`)
)

// ExtractHTML follows the behavior of the Python backend for existing projects,
// including documents with a DOCTYPE and partial HTML wrapped in Markdown.
func ExtractHTML(text string) string {
	for {
		match := fileTag.FindStringSubmatch(text)
		if match == nil {
			break
		}
		text = strings.TrimSpace(match[1])
	}
	text = markdownEnd.ReplaceAllString(markdownStart.ReplaceAllString(text, ""), "")
	if doc := docType.FindString(text); doc != "" {
		return doc
	}
	if doc := htmlTag.FindString(text); doc != "" {
		return doc
	}
	return text
}

func NormalizeBabel(html string) string {
	return babelCDN.ReplaceAllString(html, "https://unpkg.com/@babel/standalone@7.25.6/babel.min.js")
}
