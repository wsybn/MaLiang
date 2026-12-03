package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Object = map[string]any

const runColumns = "run_id,generation_id,variant_index,entry_point,provider,model,api_model_name,stack,input_mode,generation_type,status,error,created_at,completed_at,total_duration_ms,llm_time_ms,tool_time_ms,num_llm_calls,num_tool_calls,input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,total_tokens,total_cost_usd,has_unpriced_calls,size_bytes,eval_session,eval_set,input_file,input_image_sha256"

func (d *Database) runs(suffix string, arg any) ([]Object, error) {
	rows, err := d.Query("SELECT "+runColumns+" FROM runs "+suffix, arg)
	for _, r := range rows {
		v, _ := r["has_unpriced_calls"].(int64)
		r["has_unpriced_calls"] = v != 0
	}
	return rows, err
}
func (d *Database) ListRuns(limit int) (Object, error) {
	rows := []Object{}
	var size int64
	var err error
	if d.HasIndex() {
		rows, err = d.runs("ORDER BY created_at DESC, run_id DESC LIMIT ?", max(1, min(1000, limit)))
		size = Size(d.RunsDir)
	}
	return Object{"runs": rows, "total_size_bytes": size, "runs_directory": d.RunsDir}, err
}
func (d *Database) Run(id string) (Object, error) {
	if !RunID.MatchString(id) {
		return nil, APIError{400, "Invalid run id"}
	}
	if !d.HasIndex() {
		return nil, APIError{404, "No runs recorded"}
	}
	rows, err := d.runs("WHERE run_id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, APIError{404, "Run not found"}
	}
	return rows[0], nil
}
func (d *Database) Detail(id string, deltas bool) (Object, error) {
	row, err := d.Run(id)
	if err != nil {
		return nil, err
	}
	result := []Object{}
	root, err := os.OpenRoot(d.RunsDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join(id, "events.jsonl"))
	if err == nil {
		defer f.Close()
		r := bufio.NewReader(f)
		for {
			line, e := r.ReadBytes('\n')
			var event Object
			if json.Unmarshal(line, &event) == nil && event != nil && (deltas || event["type"] != "stream_delta") {
				result = append(result, event)
			}
			if e != nil {
				if !errors.Is(e, io.EOF) {
					return nil, e
				}
				break
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return Object{"run": row, "events": result}, nil
}

var reportCost = regexp.MustCompile(`"cost_usd"\s*:\s*(null|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)`)

func (d *Database) Reports() (Object, error) {
	files, err := os.ReadDir(d.ReportsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	rows := []Object{}
	for _, file := range files {
		m := ReportName.FindStringSubmatch(file.Name())
		if m == nil || !file.Type().IsRegular() {
			continue
		}
		st, err := file.Info()
		if err != nil {
			continue
		}
		t, err := time.Parse("20060102_150405", m[1]+"_"+m[2])
		if err != nil {
			continue
		}
		turn, _ := strconv.Atoi(m[4])
		var cost *float64
		f, e := os.Open(filepath.Join(d.ReportsDir, file.Name()))
		if e == nil {
			tail := make([]byte, min(st.Size(), 2048))
			n, _ := f.ReadAt(tail, max(0, st.Size()-2048))
			f.Close()
			matches := reportCost.FindAllSubmatch(tail[:n], -1)
			if len(matches) > 0 {
				v, err := strconv.ParseFloat(string(matches[len(matches)-1][1]), 64)
				if err == nil {
					cost = &v
				}
			}
		}
		rows = append(rows, Object{"filename": file.Name(), "provider": m[5], "model": m[6], "created_at": Timestamp(t), "session_id": m[3], "turn": turn, "size_bytes": st.Size(), "cost_usd": cost})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		t, u := rows[i]["created_at"].(string), rows[j]["created_at"].(string)
		if t != u {
			return t > u
		}
		return rows[i]["turn"].(int) > rows[j]["turn"].(int)
	})
	return Object{"reports": rows, "total_size_bytes": Size(d.Config.LogsDir), "reports_directory": d.ReportsDir}, nil
}
func (d *Database) Report(name string) (json.RawMessage, error) {
	if !ReportName.MatchString(name) {
		return nil, APIError{400, "Invalid report filename"}
	}
	root, err := os.OpenRoot(d.ReportsDir)
	if os.IsNotExist(err) {
		return nil, APIError{404, "Report not found"}
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	b, err := root.ReadFile(name)
	if os.IsNotExist(err) {
		return nil, APIError{404, "Report not found"}
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, APIError{500, "Failed to read report: invalid JSON"}
	}
	return b, nil
}
func (d *Database) Prune(days int, runs bool) (Object, error) {
	if days < 1 {
		return nil, APIError{400, "max_age_days must be >= 1"}
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	dir := d.Config.LogsDir
	if runs {
		dir = d.RunsDir
	}
	count := 0
	var freed int64
	var prune func(string, bool) error
	prune = func(folder string, reportsOnly bool) error {
		entries, err := os.ReadDir(folder)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			st, err := entry.Info()
			if err != nil {
				continue
			}
			path := filepath.Join(folder, entry.Name())
			if runs && (!entry.IsDir() || !RunID.MatchString(entry.Name())) {
				continue
			}
			if !runs && !reportsOnly && entry.Name() == "agent_runs" {
				continue
			}
			if !runs && !reportsOnly && entry.Name() == "prompt_reports" {
				if entry.IsDir() {
					if err = prune(path, true); err != nil {
						return err
					}
				}
				continue
			}
			if reportsOnly && !st.Mode().IsRegular() || !st.ModTime().Before(cutoff) {
				continue
			}
			size := st.Size()
			if entry.IsDir() {
				size = Size(path)
			}
			if err = os.RemoveAll(path); err != nil {
				return err
			}
			count++
			freed += size
			if runs && d.HasIndex() {
				if err = d.Exec("DELETE FROM runs WHERE run_id=?", entry.Name()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := prune(dir, false); err != nil {
		return nil, err
	}
	if runs && d.HasIndex() {
		rows, err := d.Query("SELECT run_id,run_dir FROM runs")
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			path, _ := r["run_dir"].(string)
			st, err := os.Stat(path)
			if errors.Is(err, fs.ErrNotExist) || (err == nil && !st.IsDir()) {
				if err := d.Exec("DELETE FROM runs WHERE run_id=?", r["run_id"]); err != nil {
					return nil, err
				}
			}
		}
	}
	return Object{"deleted_count": count, "freed_bytes": freed}, nil
}
func (d *Database) Output(id, name string) (*os.File, error) {
	if _, err := d.Run(id); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(d.RunsDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names := []string{"final_selfcontained.html", "final.html"}
	msg := "Run has no captured output"
	if name != "" {
		if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\") {
			return nil, APIError{400, "Invalid asset path"}
		}
		names = []string{filepath.Join("assets", name)}
		msg = "Asset not found"
	}
	for _, n := range names {
		f, err := root.Open(filepath.Join(id, n))
		if err == nil {
			if st, e := f.Stat(); e == nil && st.Mode().IsRegular() {
				return f, nil
			}
			f.Close()
		}
	}
	return nil, APIError{404, msg}
}
