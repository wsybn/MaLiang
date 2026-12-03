package generation

import (
	"embed"
	"errors"
	"strings"

	"screenshot-to-code/backend/internal/model"
)

//go:embed templates/*.txt
var templates embed.FS

func template(name string) string {
	b, e := templates.ReadFile("templates/" + name + ".txt")
	if e != nil {
		panic(e)
	}
	return string(b)
}
func BuildPrompt(q Request) ([]model.Message, error) {
	stack := "Selected stack: " + q.Stack + "."
	imagePolicy := disabledImagePolicy
	if q.GenerateImages {
		imagePolicy = enabledImagePolicy
	}
	design := ""
	if d := strings.TrimSpace(q.Design); d != "" {
		design = strings.ReplaceAll(template("design"), "{{design}}", d)
	}
	msgs := []model.Message{{Role: "system", Text: template("system")}}
	if q.Operation == "update" {
		prefix := stack + "\n\n" + imagePolicy
		if design != "" {
			prefix += "\n\n" + strings.TrimSpace(design)
		}
		if len(q.History) > 0 {
			firstUser := false
			for _, item := range q.History {
				if !firstUser && item.Role == "user" {
					firstUser = true
					if strings.TrimSpace(item.Text) != "" {
						item.Text = prefix + "\n\n" + item.Text
					} else {
						item.Text = prefix
					}
				}
				msgs = append(msgs, historyMessage(item))
			}
			if !firstUser {
				return nil, errors.New("Update history must include at least one user message")
			}
			return msgs, nil
		}
		if strings.TrimSpace(q.File.Content) == "" {
			return nil, errors.New("Update requests require history or fileState.content")
		}
		t := q.Prompt
		text := strings.TrimSpace(t.FullText)
		if text == "" {
			text = strings.TrimSpace(t.Text)
		}
		if text == "" {
			text = "Apply the requested update."
		}
		path := q.File.Path
		if path == "" {
			path = "index.html"
		}
		t.Role = "user"
		t.Text = prefix + "\n\nYou are editing an existing file.\n\n<current_file path=\"" + path + "\">\n" + q.File.Content + "\n</current_file>\n\n<change_request>\n" + text + "\n</change_request>"
		return append(msgs, historyMessage(t)), nil
	}
	if q.Mode != "text" && q.Mode != "image" && q.Mode != "video" {
		return nil, errors.New("Unsupported input mode: " + q.Mode)
	}
	text := strings.NewReplacer("{{text_prompt}}", q.Prompt.Text, "{{selected_stack}}", stack, "{{image_policy}}", imagePolicy, "{{design_system_block}}", design).Replace(template(q.Mode))
	if q.Mode == "text" {
		return append(msgs, model.Message{Role: "user", Text: text}), nil
	}
	urls := q.Prompt.Images
	if q.Mode == "video" {
		if len(q.Prompt.Videos) == 0 {
			return nil, errors.New("Video mode requires a video to be provided")
		}
		urls = q.Prompt.Videos[:1]
	}
	if strings.TrimSpace(q.Prompt.Text) != "" {
		text += "\n\nAdditional instructions: " + q.Prompt.Text
	}
	return append(msgs, model.UserMedia(text, urls)), nil
}
func historyMessage(t Turn) model.Message {
	if t.Role == "user" && len(t.Images)+len(t.Videos) > 0 {
		return model.UserMedia(t.Text, append(append([]string{}, t.Images...), t.Videos...))
	}
	text := t.Text
	if t.Role == "assistant" {
		text = strings.TrimSpace(text)
		if !(strings.HasPrefix(text, "<file ") && strings.HasSuffix(text, "</file>")) {
			text = "<file path=\"index.html\">\n" + text + "\n</file>"
		}
	}
	return model.Message{Role: t.Role, Text: text}
}
