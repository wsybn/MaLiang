package generation

import (
	"fmt"
	"screenshot-to-code/backend/internal/model"
	"strings"
	"unicode/utf8"
)

func promptText(m model.Message, separator string) (string, int) {
	if m.Parts == nil {
		return m.Text, 0
	}
	var parts []string
	n := 0
	for _, p := range m.Parts {
		if p.Type == "text" {
			parts = append(parts, p.Text)
		} else if p.Image != nil {
			n++
		}
	}
	return strings.Join(parts, separator), n
}
func PromptSummary(messages []model.Message, truncate bool) string {
	lines := make([]string, len(messages))
	for i, m := range messages {
		s, n := promptText(m, " ")
		r := []rune(strings.TrimSpace(s))
		s = string(r)
		if truncate && len(r) > 40 {
			s = string(r[:40]) + "..."
		}
		lines[i] = "  " + strings.ToUpper(m.Role) + ": " + s
		if n > 0 {
			lines[i] += fmt.Sprintf(" + [%d images]", n)
		}
	}
	return strings.Join(lines, "\n")
}
func wrapWords(s string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}
func PromptPreview(messages []model.Message, limit int) string {
	var lines []string
	for i, m := range messages {
		s, n := promptText(m, "\n")
		s = strings.TrimSpace(s)
		code := false
		for _, marker := range []string{"```", "<html", "<!DOCTYPE", "function ", "class "} {
			if strings.Contains(s, marker) {
				code = true
				break
			}
		}
		if !code {
			s = strings.Join(strings.Fields(s), " ")
		}
		if s == "" {
			s = "(no text)"
		}
		r := []rune(s)
		if limit > 0 && len(r) > limit {
			head := strings.TrimRight(string(r[:limit/2]), " \t\n\r")
			tail := strings.TrimLeft(string(r[len(r)-limit/4:]), " \t\n\r")
			s = fmt.Sprintf("%s ... [collapsed %d chars] ... %s", head, len(r)-utf8.RuneCountInString(head)-utf8.RuneCountInString(tail), tail)
		}
		title := fmt.Sprintf("%d. %s", i+1, strings.ToUpper(m.Role))
		if n > 0 {
			title += fmt.Sprintf(" [%d media]", n)
		}
		lines = append(lines, title)
		for _, row := range wrapWords(s, 100) {
			lines = append(lines, "   "+row)
		}
	}
	return strings.Join(lines, "\n")
}
func frame(title, s string, maxWidth int) string {
	lines := strings.Split(s, "\n")
	width := 20
	for _, l := range lines {
		width = max(width, min(maxWidth, utf8.RuneCountInString(l)))
	}
	var out strings.Builder
	border := strings.Repeat("─", width+2)
	fmt.Fprintf(&out, "┌%s┐\n", border)
	pad := strings.Repeat(" ", (width-len(title))/2)
	fmt.Fprintf(&out, "│ %-*s │\n├%s┤\n", width, pad+title, border)
	for _, l := range lines {
		rows := []string{l}
		if utf8.RuneCountInString(l) > width {
			rows = wrapWords(l, width)
		}
		for _, row := range rows {
			fmt.Fprintf(&out, "│ %-*s │\n", width, row)
		}
	}
	fmt.Fprintf(&out, "└%s┘\n", border)
	return out.String()
}
