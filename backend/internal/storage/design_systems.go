package storage

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Design struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Created string `json:"createdAt"`
	Updated string `json:"updatedAt"`
}

func (d *Database) readDesigns() ([]Design, error) {
	b, err := os.ReadFile(d.Config.DesignFile)
	if os.IsNotExist(err) {
		return []Design{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, APIError{500, "Design systems storage is not valid JSON"}
	}
	var vals []any
	if json.Unmarshal(b, &vals) != nil || vals == nil {
		return nil, APIError{500, "Design systems storage must contain a list"}
	}
	out := []Design{}
	for _, v := range vals {
		row, ok := v.(map[string]any)
		if !ok {
			continue
		}
		valid := true
		for _, key := range []string{"id", "name", "createdAt", "updatedAt"} {
			if _, ok := row[key]; !ok {
				valid = false
			}
		}
		if !valid {
			continue
		}
		get := func(k string) string {
			v, ok := row[k]
			if !ok {
				return ""
			}
			if v == nil {
				return "None"
			}
			return fmt.Sprint(v)
		}
		out = append(out, Design{get("id"), get("name"), get("content"), get("createdAt"), get("updatedAt")})
	}
	return out, nil
}
func atomicJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".stc-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func (d *Database) Designs() ([]Design, error) {
	d.designMu.Lock()
	defer d.designMu.Unlock()
	return d.readDesigns()
}
func (d *Database) ChangeDesign(id string, name, content *string, remove bool) (Design, error) {
	d.designMu.Lock()
	defer d.designMu.Unlock()
	all, err := d.readDesigns()
	if err != nil {
		return Design{}, err
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000000-07:00")
	row := Design{ID: id, Created: now}
	index := -1
	if id != "" {
		for i, v := range all {
			if v.ID == id {
				index = i
				row = v
				break
			}
		}
		if index < 0 {
			return row, APIError{404, "Design system not found"}
		}
	} else {
		row.ID = uuid.NewString()
	}
	if remove {
		all = append(all[:index], all[index+1:]...)
	} else {
		if name != nil {
			row.Name = strings.TrimSpace(*name)
			if row.Name == "" {
				return row, APIError{400, "Design system name is required"}
			}
		}
		if content != nil {
			row.Content = *content
		}
		row.Updated = now
		if index < 0 {
			all = append(all, row)
		} else {
			all[index] = row
		}
	}
	return row, atomicJSON(d.Config.DesignFile, all)
}
