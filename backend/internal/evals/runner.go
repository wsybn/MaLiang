package evals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"screenshot-to-code/backend/internal/agent"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/storage"
	"slices"
	"strings"
	"time"
)

type Request struct {
	Models []string `json:"models"`
	Stack  string   `json:"stack"`
	Files  []string `json:"files"`
	Diff   bool     `json:"diff_mode"`
	Set    string   `json:"set_name"`
}
type WorkItem struct{ File, Brief, Output string }
type ModelBatch struct {
	Name, OutputDir string
	Items           []WorkItem
	Skipped         int
	modelErr        error
}
type Batch struct {
	Request  Request
	Session  *Session
	Groups   []ModelBatch
	InputDir string
}

func Validate(stack, name string) error {
	if stack == "" {
		return errors.New("No stack was provided")
	}
	if name == "" {
		return errors.New("No model was provided")
	}
	if !slices.Contains(generation.Stacks, stack) {
		return fmt.Errorf("Invalid generated code config: %s", stack)
	}
	if _, ok := model.Lookup(name); !ok {
		return fmt.Errorf("'%s' is not a valid Llm", name)
	}
	return nil
}
func (s *Suite) Prepare(q Request) (Batch, error) {
	return s.prepare(q, false)
}

func (s *Suite) PrepareStream(q Request) (Batch, error) {
	return s.prepare(q, true)
}

func (s *Suite) prepare(q Request, stream bool) (Batch, error) {
	b := Batch{Request: q, InputDir: filepath.Join(s.Dir(), "inputs")}
	if len(q.Models) == 0 {
		return b, nil
	}
	for _, name := range q.Models {
		err := Validate(q.Stack, name)
		if err != nil && (!stream || !slices.Contains(generation.Stacks, q.Stack)) {
			return b, err
		}
		b.Groups = append(b.Groups, ModelBatch{Name: name, modelErr: err})
	}
	var set Set
	var err error
	if q.Set != "" {
		set, err = s.GetSet(q.Set)
		if err != nil {
			return b, err
		}
		if set.Count == 0 {
			return b, fail(400, fmt.Sprintf("Eval set '%s' has no images", q.Set))
		}
		b.Session, err = s.CreateSession(q.Set, "", true)
		if err != nil {
			return b, err
		}
		b.InputDir = filepath.Join(s.Dir(), "sets", q.Set, "inputs")
	}
	var items []WorkItem
	if set.Kind == "text" {
		wanted := map[string]bool{}
		for _, raw := range q.Files {
			wanted[filepath.Base(raw)] = true
		}
		for _, v := range set.Briefs {
			if len(q.Files) == 0 || wanted[v.ID] {
				items = append(items, WorkItem{File: v.ID, Brief: v.Text})
			}
		}
	} else {
		files := q.Files
		if len(files) == 0 {
			entries, e := os.ReadDir(b.InputDir)
			if e != nil {
				return b, e
			}
			for _, entry := range entries {
				if entry.Type().IsRegular() {
					files = append(files, entry.Name())
				}
			}
		}
		for _, name := range files {
			if strings.HasSuffix(name, ".png") {
				items = append(items, WorkItem{File: filepath.Base(name)})
			}
		}
	}
	resultsDir := filepath.Join(s.Dir(), "results")
	var previous *os.Root
	if q.Diff && b.Session == nil {
		previous, _ = os.OpenRoot(resultsDir)
		if previous != nil {
			defer previous.Close()
		}
	}
	date := time.Now().Format("Jan_02_2006")
	for i := range b.Groups {
		group := &b.Groups[i]
		name := group.Name
		folder := date + "_" + name + "_" + q.Stack
		if group.modelErr == nil {
			group.OutputDir = filepath.Join(resultsDir, folder)
		}
		skip := map[string]bool{}
		if q.Diff && b.Session != nil {
			rows, e := s.Generation.DB.Query("SELECT DISTINCT input_file FROM runs WHERE eval_session=? AND model=? AND stack=? AND status='completed' AND input_file IS NOT NULL", b.Session.ID, name, q.Stack)
			if e != nil {
				return b, e
			}
			for _, row := range rows {
				skip[str(row["input_file"])] = true
			}
		}
		for _, item := range items {
			item.Output = strings.TrimSuffix(item.File, filepath.Ext(item.File)) + "_0.html"
			exists := skip[item.File]
			// A retired model can still have past results. Only inspect a
			// single folder under the results root, even for an unknown name.
			if previous != nil && filepath.Base(folder) == folder && filepath.IsLocal(folder) {
				_, e := previous.Stat(filepath.Join(folder, item.Output))
				exists = e == nil
			}
			if q.Diff && exists {
				group.Skipped++
				continue
			}
			group.Items = append(group.Items, item)
		}
	}
	return b, nil
}
func normalizeAssets(page, base string) string {
	prefix := strings.TrimRight(base, "/") + "/local-assets/"
	return strings.NewReplacer("https://localhost:5173/local-assets/", prefix, "http://localhost:5173/local-assets/", prefix, "http://127.0.0.1:5173/local-assets/", prefix, "\"/local-assets/", "\""+prefix, "'/local-assets/", "'"+prefix, "url(/local-assets/", "url("+prefix).Replace(page)
}

type completion struct {
	item     WorkItem
	html     string
	duration float64
	retries  int
	err      error
}

func (s *Suite) generateItem(ctx context.Context, b Batch, name string, item WorkItem, raw string) completion {
	cfg := s.Generation.DB.Config
	q := generation.Request{Mode: "image", Operation: "create", Stack: b.Request.Stack, GenerateImages: true, ExtractAssets: true, OpenAIKey: cfg.OpenAIKey, OpenAIBase: cfg.OpenAIBaseURL, AnthropicKey: cfg.AnthropicKey, GeminiKey: cfg.GeminiKey, ReplicateKey: cfg.ReplicateKey}
	if item.Brief != "" {
		q.Mode = "text"
		q.Prompt.Text = item.Brief
	} else {
		q.Prompt.Images = []string{raw}
	}
	info := storage.RunInfo{Entry: "eval", Mode: q.Mode, Stack: q.Stack, Operation: q.Operation, Set: b.Request.Set, Input: item.File}
	if b.Session != nil {
		info.Session = b.Session.ID
	}
	res := completion{item: item}
	messages, e := generation.BuildPrompt(q)
	if e != nil {
		res.err = e
		return res
	}
	store := assets.NewStore(cfg.Assets, cfg.AssetBaseURL)
	for attempt := 0; attempt <= 2; attempt++ {
		if ctx.Err() != nil {
			res.err = ctx.Err()
			return res
		}
		info.Generation = generation.ID()
		start := time.Now()
		res.html, res.err = s.Generation.Variant(ctx, q, messages, name, store, info, nil)
		res.duration = time.Since(start).Seconds()
		res.retries = attempt
		if res.err == nil || errors.Is(res.err, agent.ErrBudget) {
			break
		}
	}
	return res
}
func (s *Suite) group(ctx context.Context, b Batch, g ModelBatch, emit func(Object)) ([]string, error) {
	if err := os.MkdirAll(g.OutputDir, 0755); err != nil {
		return nil, err
	}
	output, err := os.OpenRoot(g.OutputDir)
	if err != nil {
		return nil, err
	}
	defer output.Close()
	var input *os.Root
	refs := map[string]string{}
	for _, item := range g.Items {
		if item.Brief != "" {
			continue
		}
		if _, ok := refs[item.File]; ok {
			continue
		}
		if input == nil {
			input, err = os.OpenRoot(b.InputDir)
			if err != nil {
				return nil, err
			}
			defer input.Close()
		}
		raw, e := input.ReadFile(item.File)
		if e != nil {
			return nil, e
		}
		refs[item.File] = assets.DataURL(raw, "image/png")
	}
	results := make(chan completion, len(g.Items))
	for _, item := range g.Items {
		go func() { results <- s.generateItem(ctx, b, g.Name, item, refs[item.File]) }()
	}
	files := []string{}
	var timings, failures []string
	for i := range g.Items {
		res := <-results
		item := res.item
		ev := Object{"type": "task_complete", "completed_tasks": i + 1, "total_tasks": len(g.Items), "input_file": item.File, "attempt_idx": 0, "success": false, "retries_used": res.retries}
		if res.err != nil {
			ev["error"] = res.err.Error()
			failures = append(failures, fmt.Sprintf("Input: %s, Attempt: 0, OutputFile: %s, Retries: %d, Error: Generation failed - %s", item.File, item.Output, res.retries, res.err))
		} else if e := writeFile(output, item.Output, []byte(normalizeAssets(res.html, s.Generation.DB.Config.AssetBaseURL))); e != nil {
			ev["error"] = e.Error()
			delete(ev, "retries_used")
			failures = append(failures, fmt.Sprintf("Input: %s, Attempt: 0, OutputFile: %s, Error: Writing to file failed - %s", item.File, item.Output, e))
		} else {
			ev["success"] = true
			ev["output_file"] = item.Output
			ev["duration_seconds"] = res.duration
			files = append(files, item.Output)
			timings = append(timings, fmt.Sprintf("%s: %.2f seconds", item.Output, res.duration))
		}
		emit(ev)
	}
	if len(timings) > 0 {
		f, e := output.OpenFile("generation_times.txt", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0644)
		if e != nil {
			return files, e
		}
		pre := "\n"
		if st, e := f.Stat(); e == nil && st.Size() == 0 {
			pre = "Model: " + g.Name + "\n"
		}
		_, e = f.WriteString(pre + strings.Join(timings, "\n"))
		ce := f.Close()
		if e != nil {
			return files, e
		}
		if ce != nil {
			return files, ce
		}
	}
	if len(failures) > 0 {
		if err := writeFile(output, "failed_tasks.txt", []byte(strings.Join(failures, "\n"))); err != nil {
			return files, err
		}
	}
	return files, ctx.Err()
}
func (s *Suite) Run(ctx context.Context, b Batch, emit func(Object)) ([]string, error) {
	if emit == nil {
		emit = func(Object) {}
	}
	per := map[string]int{}
	skips := map[string]int{}
	for _, g := range b.Groups {
		per[g.Name] = len(g.Items)
		skips[g.Name] = g.Skipped
	}
	total, skip := 0, 0
	for n, count := range per {
		total += count
		skip += skips[n]
	}
	var sessionID, sessionName *string
	if b.Session != nil {
		sessionID, sessionName = &b.Session.ID, &b.Session.Name
	}
	emit(Object{"type": "start", "total_models": len(b.Groups), "tasks_per_model": per, "total_tasks": total, "completed_tasks": 0, "diff_mode": b.Request.Diff, "total_skipped_existing": skip, "eval_set": nullable(b.Request.Set), "eval_session_id": sessionID, "eval_session_name": sessionName})
	outs := []string{}
	offset := 0
	for idx, g := range b.Groups {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		emit(Object{"type": "model_start", "model": g.Name, "model_index": idx + 1, "total_models": len(b.Groups), "model_tasks": len(g.Items), "model_skipped_existing": g.Skipped})
		if g.modelErr != nil {
			return outs, g.modelErr
		}
		files, err := s.group(ctx, b, g, func(e Object) {
			e["model"] = g.Name
			e["model_index"] = idx + 1
			e["total_models"] = len(b.Groups)
			e["global_completed_tasks"] = offset + e["completed_tasks"].(int)
			e["global_total_tasks"] = total
			emit(e)
		})
		if err != nil {
			return nil, err
		}
		outs = append(outs, files...)
		offset += len(g.Items)
	}
	emit(Object{"type": "complete", "completed_tasks": total, "total_tasks": total, "output_files": outs})
	return outs, nil
}
