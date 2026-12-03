package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"screenshot-to-code/backend/internal/costs"
	"screenshot-to-code/backend/internal/model"
	"screenshot-to-code/backend/internal/providers"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type RunInfo struct {
	AssetBaseURL                                       string
	Generation                                         string
	Variant                                            int
	Entry, Stack, Mode, Operation, Session, Set, Input string
}
type Recorder struct {
	db                                                       *Database
	spec                                                     model.Spec
	info                                                     RunInfo
	ID, dir, reportID, reportPath                            string
	report                                                   Object
	started, stepTime, firstDelta, firstThought, lastThought time.Time
	step, seq                                                int
	ended                                                    bool
	stepStart, thought                                       string
	progress                                                 map[string]int
	toolTimes                                                map[string]time.Time
	usage                                                    costs.Usage
	cost                                                     float64
	priced, unpriced                                         bool
	llmMillis, toolMillis                                    int64
	base                                                     Object
	llms, tools, toolFiles                                   []Object
	downloads                                                sync.WaitGroup
	urls                                                     map[string]bool
	savedAssetFiles                                          map[string]string
}

func nonempty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func logError(err error) {
	if err != nil {
		log.Printf("run log: %v", err)
	}
}
func (d *Database) Start(info RunInfo, spec model.Spec, messages []model.Message) *Recorder {
	if !d.Config.Reports {
		return nil
	}
	now := time.Now()
	id := "run_" + now.Format("20060102_150405") + "_" + providers.NewID("")
	r := &Recorder{db: d, spec: spec, info: info, ID: id, dir: filepath.Join(d.RunsDir, id), reportID: providers.NewID(""), started: now, progress: map[string]int{}, toolTimes: map[string]time.Time{}, urls: map[string]bool{}, llms: []Object{}, tools: []Object{}, toolFiles: []Object{}}
	var imageHash any
outer:
	for _, m := range messages {
		for _, p := range m.Parts {
			if p.Image != nil && strings.HasPrefix(p.Image.URL, "data:image/") {
				_, encoded, ok := strings.Cut(p.Image.URL, ",")
				if ok {
					if b, err := base64.StdEncoding.DecodeString(encoded); err == nil {
						hash := sha256.Sum256(b)
						imageHash = hex.EncodeToString(hash[:])
						break outer
					}
				}
			}
		}
	}
	r.base = Object{"run_id": id, "generation_id": info.Generation, "variant_index": info.Variant, "entry_point": info.Entry, "provider": spec.Provider, "model": spec.Name, "stack": nonempty(info.Stack), "input_mode": nonempty(info.Mode), "generation_type": nonempty(info.Operation), "eval_session": nonempty(info.Session), "eval_set": nonempty(info.Set), "input_file": nonempty(info.Input), "input_image_sha256": imageHash}
	start := maps.Clone(r.base)
	start["prompt_messages"] = messages
	r.event("run_start", start)
	logError(d.Exec("INSERT INTO runs(run_id,generation_id,variant_index,entry_point,provider,model,stack,input_mode,generation_type,status,created_at,run_dir,eval_session,eval_set,input_file,input_image_sha256) VALUES (?,?,?,?,?,?,?,?,?,'running',?,?,?,?,?,?)", id, info.Generation, info.Variant, info.Entry, spec.Provider, spec.Name, nonempty(info.Stack), nonempty(info.Mode), nonempty(info.Operation), Timestamp(now), r.dir, nonempty(info.Session), nonempty(info.Set), nonempty(info.Input), imageHash))
	return r
}
func (r *Recorder) event(kind string, v Object) {
	r.seq++
	v = maps.Clone(v)
	v["seq"] = r.seq
	v["ts_ms"] = time.Now().UnixMilli()
	v["type"] = kind
	if err := os.MkdirAll(r.dir, 0755); err != nil {
		logError(err)
		return
	}
	f, err := os.OpenFile(filepath.Join(r.dir, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logError(err)
		return
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	logError(enc.Encode(v))
}

var modelSanitize = regexp.MustCompile("[^A-Za-z0-9.-]+")

func (r *Recorder) Request(v any) {
	if r == nil {
		return
	}
	r.step++
	r.stepTime = time.Now()
	r.stepStart = Timestamp(r.stepTime)
	r.firstDelta = time.Time{}
	r.firstThought = time.Time{}
	r.lastThought = time.Time{}
	r.thought = ""
	r.report = nil
	r.reportPath = ""
	// Materialize before the SDK mutates its conversation on the next turn.
	raw, err := json.Marshal(v)
	if err != nil {
		logError(err)
		return
	}
	payload := json.RawMessage(raw)
	r.event("llm_call_start", Object{"step": r.step, "provider": r.spec.Provider, "api_model_name": r.spec.APIName, "request": payload})
	r.report = Object{"version": 1, "provider": r.spec.Provider, "model": r.spec.Name, "api_model_name": r.spec.APIName, "session_id": r.reportID, "turn": r.step, "created_at": r.stepStart, "request": payload, "usage": nil}
	name := fmt.Sprintf("prompt_report_%s_%s_t%02d_%s_%s.json", r.stepTime.Format("20060102_150405"), r.reportID, r.step, r.spec.Provider, strings.Trim(modelSanitize.ReplaceAllString(r.spec.APIName, "-"), "-"))
	r.reportPath = filepath.Join(r.db.ReportsDir, name)
	logError(atomicJSON(r.reportPath, r.report))
}
func (r *Recorder) Delta(e providers.Delta, id string) {
	if r == nil {
		return
	}
	now := time.Now()
	if r.firstDelta.IsZero() {
		r.firstDelta = now
	}
	delta := Object{"step": r.step, "event_id": nonempty(id)}
	switch e.Type {
	case "thinking_delta":
		if r.firstThought.IsZero() {
			r.firstThought = now
		}
		r.lastThought = now
		r.thought += e.Text
		delta["kind"] = "thinking"
		delta["text"] = e.Text
	case "assistant_delta":
		delta["kind"] = "assistant"
		delta["text"] = e.Text
	default:
		args, ok := e.Arguments.(string)
		if !ok {
			b, _ := json.Marshal(e.Arguments)
			args = string(b)
		}
		letters := []rune(args)
		n := r.progress[e.ID]
		delta["kind"] = "tool_call"
		delta["tool_call_id"] = e.ID
		delta["tool_name"] = e.Name
		delta["args_len"] = len(letters)
		delta["args_delta"] = string(letters[min(n, len(letters)):])
		r.progress[e.ID] = max(n, len(letters))
	}
	r.event("stream_delta", delta)
}
func elapsed(a, b time.Time) any {
	if a.IsZero() || b.IsZero() {
		return nil
	}
	return b.Sub(a).Milliseconds()
}
func (r *Recorder) Response(t providers.Turn) {
	if r == nil {
		return
	}
	dt := time.Since(r.stepTime).Milliseconds()
	r.llmMillis += dt
	first := elapsed(r.stepTime, r.firstDelta)
	thinking := elapsed(r.firstThought, r.lastThought)
	var price *float64
	var tokens [5]any
	if u := t.Usage; u != nil {
		r.usage.Add(*u)
		price = u.Cost(r.spec.APIName)
		tokens = [5]any{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Total}
		if r.report != nil {
			r.report["usage"] = Object{"input_tokens": u.Input, "output_tokens": u.Output, "cache_read": u.CacheRead, "cache_write": u.CacheWrite, "total_tokens": u.Total, "cache_hit_rate_percent": u.CacheHitPercent(), "cost_usd": price}
			logError(atomicJSON(r.reportPath, r.report))
		}
	}
	if price != nil {
		r.priced = true
		r.cost += *price
	} else {
		r.unpriced = true
	}
	row := Object{"step": r.step, "started_at": r.stepStart, "duration_ms": dt, "thinking_ms": thinking, "time_to_first_delta_ms": first, "usage": t.Usage, "cost_usd": price, "num_tool_calls": len(t.Calls)}
	r.llms = append(r.llms, row)
	detail := maps.Clone(row)
	detail["thinking_text"] = r.thought
	detail["assistant_text"] = t.Text
	calls := t.Calls
	if calls == nil {
		calls = []providers.Call{}
	}
	detail["tool_calls"] = calls
	r.event("llm_call_end", detail)
	logError(r.db.Exec("INSERT OR REPLACE INTO llm_calls(run_id,step,started_at,duration_ms,thinking_ms,time_to_first_delta_ms,input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,total_tokens,cost_usd,num_tool_calls) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)", r.ID, r.step, r.stepStart, dt, thinking, first, tokens[0], tokens[1], tokens[2], tokens[3], tokens[4], price, len(calls)))
}
func (r *Recorder) ToolStart(id string, c providers.Call) {
	if r == nil {
		return
	}
	r.toolTimes[id] = time.Now()
	r.event("tool_call_start", Object{"step": r.step, "tool_event_id": id, "tool_call_id": c.ID, "name": c.Name, "arguments": c.Arguments})
}

var safeEvent = regexp.MustCompile("[^A-Za-z0-9_-]")

func (r *Recorder) rememberSavedAssets(result providers.Result) {
	images, _ := result.Data["images"].([]Object)
	for _, image := range images {
		raw, _ := image["public_url"].(string)
		if image["status"] != "ok" || raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") {
			continue
		}
		name, ok := strings.CutPrefix(u.Path, "/local-assets/")
		if !ok || !filepath.IsLocal(name) || filepath.Base(name) != name {
			continue
		}
		if r.savedAssetFiles == nil {
			r.savedAssetFiles = make(map[string]string)
		}
		r.savedAssetFiles[raw] = name
	}
}

func (r *Recorder) ToolEnd(ctx context.Context, id string, c providers.Call, res providers.Result) {
	if r == nil {
		return
	}
	dt := time.Since(r.toolTimes[id]).Milliseconds()
	delete(r.toolTimes, id)
	r.toolMillis += dt
	if c.Name == "save_assets" && res.OK {
		r.rememberSavedAssets(res)
	}
	row := Object{"step": r.step, "name": c.Name, "ok": res.OK, "duration_ms": dt, "summary": res.Summary}
	r.tools = append(r.tools, row)
	detail := maps.Clone(row)
	detail["tool_event_id"] = id
	detail["result"] = res.Data
	var length any
	if res.Updated != "" {
		length = utf8.RuneCountInString(res.Updated)
	}
	detail["updated_content_len"] = length
	media := []Object{}
	for _, m := range res.Media {
		var n any
		if m.Bytes != nil {
			n = len(m.Bytes)
		}
		media = append(media, Object{"display_name": m.Name, "mime_type": m.MIME, "image_url": nonempty(m.URL), "data_len": n})
	}
	detail["multimodal_parts"] = media
	r.event("tool_call_end", detail)
	b, _ := json.Marshal(res.Data)
	idx := 0
	for _, raw := range deliveryReference.FindAllString(string(b), -1) {
		if !delivery(raw) || r.urls[raw] {
			continue
		}
		r.urls[raw] = true
		index := idx
		idx++
		entry := Object{"url": raw, "tool_event_id": id, "status": "pending"}
		r.toolFiles = append(r.toolFiles, entry)
		r.downloads.Go(func() {
			blob, ext, err := r.db.Snapshots.captureRemote(ctx, raw)
			if err == nil {
				part := safeEvent.ReplaceAllString(id, "_")
				name := fmt.Sprintf("%s_%d%s", part[:min(60, len(part))], index, ext)
				rel := "tool_assets/" + name
				err = os.MkdirAll(filepath.Join(r.dir, "tool_assets"), 0755)
				if err == nil {
					err = os.WriteFile(filepath.Join(r.dir, rel), blob, 0644)
				}
				if err == nil {
					entry["status"] = "saved"
					entry["file"] = rel
					entry["bytes"] = len(blob)
					entry["sha256"] = hashPrefix(blob)
				}
			}
			if err != nil {
				entry["status"] = "failed"
				entry["error"] = err.Error()
			}
		})
	}
}
func (r *Recorder) SetCode(length int, source string) {
	if r != nil {
		r.event("set_code", Object{"content_len": length, "source": source, "step": r.step})
	}
}
func (r *Recorder) End(ctx context.Context, html string, err error) {
	if r == nil || r.ended {
		return
	}
	r.ended = true
	dt := time.Since(r.started).Milliseconds()
	r.downloads.Wait()
	if html != "" {
		logError(r.db.Snapshots.Save(ctx, r.dir, html, r.info.AssetBaseURL, r.savedAssetFiles))
	}
	var failure any
	status := "completed"
	if err != nil {
		var streamError providers.OpenAIStreamError
		var headerTimeout *providers.OpenAIHeaderTimeoutError
		switch {
		case errors.Is(err, context.Canceled):
			failure = "asyncio.exceptions.CancelledError"
		case errors.As(err, &streamError):
			failure = "openai.APIError: " + streamError.Error()
		case errors.As(err, &headerTimeout):
			failure = "openai.APITimeoutError: " + headerTimeout.Error()
		default:
			failure = err.Error()
		}
		status = "failed"
	}
	var price any
	if r.priced {
		price = r.cost
	}
	var length any
	if html != "" {
		length = utf8.RuneCountInString(html)
	}
	result := Object{"status": status, "error": failure, "total_duration_ms": dt, "llm_time_ms": r.llmMillis, "tool_time_ms": r.toolMillis, "num_llm_calls": r.step, "num_tool_calls": len(r.tools), "usage": r.usage, "total_cost_usd": price, "has_unpriced_calls": r.unpriced, "final_html_len": length}
	r.event("run_end", result)
	summary := maps.Clone(r.base)
	for _, k := range []string{"status", "error", "total_duration_ms", "llm_time_ms", "tool_time_ms", "total_cost_usd", "has_unpriced_calls"} {
		summary[k] = result[k]
	}
	now := Timestamp(time.Now())
	summary["completed_at"] = now
	summary["api_model_name"] = r.spec.APIName
	summary["llm_calls"] = r.llms
	summary["tool_calls"] = r.tools
	summary["tool_assets"] = r.toolFiles
	summary["final_html"] = nonempty(html)
	logError(atomicJSON(filepath.Join(r.dir, "run.json"), summary))
	logError(r.db.Exec("UPDATE runs SET status=?,error=?,completed_at=?,api_model_name=?,total_duration_ms=?,llm_time_ms=?,tool_time_ms=?,num_llm_calls=?,num_tool_calls=?,input_tokens=?,output_tokens=?,cache_read_tokens=?,cache_write_tokens=?,total_tokens=?,total_cost_usd=?,has_unpriced_calls=?,size_bytes=? WHERE run_id=?", status, failure, now, r.spec.APIName, dt, r.llmMillis, r.toolMillis, r.step, len(r.tools), r.usage.Input, r.usage.Output, r.usage.CacheRead, r.usage.CacheWrite, r.usage.Total, price, r.unpriced, Size(r.dir), r.ID))
}
