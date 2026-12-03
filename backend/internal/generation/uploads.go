package generation

import (
	"fmt"
	"screenshot-to-code/backend/internal/assets"
	"strings"
)

// AttachUploadedIDs annotates prompt copies only; original media is still passed to the model.
func (q *Request) AttachUploadedIDs(store assets.Store) error {
	annotate := func(t *Turn) error {
		var lines []string
		for i, img := range t.Images {
			id, err := store.Stage(img)
			if err != nil {
				return err
			}
			if id != "" {
				lines = append(lines, fmt.Sprintf("- Image %d: asset_id `%s`", i+1, id))
			}
		}
		if len(lines) > 0 {
			block := strings.ReplaceAll(template("upload"), "{{ids}}", strings.Join(lines, "\n"))
			t.Text = strings.TrimSpace(t.Text + "\n\n" + block)
		}
		return nil
	}
	if err := annotate(&q.Prompt); err != nil {
		return err
	}
	for i := range q.History {
		if q.History[i].Role == "user" {
			if err := annotate(&q.History[i]); err != nil {
				return err
			}
		}
	}
	return nil
}
