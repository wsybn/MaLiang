package evals

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/providers"
	"screenshot-to-code/backend/internal/storage"
	"slices"
	"sort"
	"time"
)

type Session struct {
	ID      string `json:"session_id"`
	Name    string `json:"name"`
	Set     string `json:"eval_set"`
	Created string `json:"created_at"`
	Active  bool   `json:"is_active"`
}

const sessionColumns = "session_id,name,eval_set,created_at,is_active"

func scanSession(row interface{ Scan(...any) error }) (*Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.Name, &s.Set, &s.Created, &s.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &s, err
}
func (s *Suite) Session(id string) (*Session, error) {
	db, e := s.Generation.DB.DB()
	if e != nil {
		return nil, e
	}
	return scanSession(db.QueryRow("SELECT "+sessionColumns+" FROM eval_sessions WHERE session_id=?", id))
}
func (s *Suite) Sessions() (Object, error) {
	db, e := s.Generation.DB.DB()
	if e != nil {
		return nil, e
	}
	rows, e := db.Query("SELECT " + sessionColumns + " FROM eval_sessions ORDER BY created_at DESC,session_id DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []Session{}
	var active *string
	for rows.Next() {
		v, e := scanSession(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, *v)
		if v.Active {
			active = &v.ID
		}
	}
	return Object{"sessions": list, "active_session_id": active}, rows.Err()
}
func (s *Suite) Active() (*Session, error) {
	db, e := s.Generation.DB.DB()
	if e != nil {
		return nil, e
	}
	return scanSession(db.QueryRow("SELECT " + sessionColumns + " FROM eval_sessions WHERE is_active=1"))
}
func (s *Suite) Activate(id string) (*Session, error) {
	db, e := s.Generation.DB.DB()
	if e != nil {
		return nil, e
	}
	tx, e := db.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	result, e := scanSession(tx.QueryRow("SELECT "+sessionColumns+" FROM eval_sessions WHERE session_id=?", id))
	if e != nil {
		return nil, e
	}
	if result == nil {
		return nil, fail(404, "Session not found")
	}
	if _, e = tx.Exec("UPDATE eval_sessions SET is_active=0 WHERE is_active=1"); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("UPDATE eval_sessions SET is_active=1 WHERE session_id=?", id); e != nil {
		return nil, e
	}
	result.Active = true
	return result, tx.Commit()
}
func (s *Suite) CreateSession(set, name string, reuse bool) (*Session, error) {
	db, e := s.Generation.DB.DB()
	if e != nil {
		return nil, e
	}
	tx, e := db.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if reuse {
		active, e := scanSession(tx.QueryRow("SELECT " + sessionColumns + " FROM eval_sessions WHERE is_active=1"))
		if e != nil {
			return nil, e
		}
		if active != nil {
			if active.Set != set {
				return nil, fail(400, fmt.Sprintf("Active session '%s' is pinned to set '%s'. Start a new session for set '%s' first (POST /eval-sessions).", active.Name, active.Set, set))
			}
			return active, nil
		}
	}
	now := time.Now()
	if name == "" {
		name = now.Format("Jan 2") + " session"
	}
	item := Session{providers.NewID("sess_" + now.Format("20060102_150405") + "_"), name, set, storage.Timestamp(now), true}
	if _, e = tx.Exec("UPDATE eval_sessions SET is_active=0 WHERE is_active=1"); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO eval_sessions("+sessionColumns+") VALUES(?,?,?,?,1)", item.ID, name, set, item.Created); e != nil {
		return nil, e
	}
	return &item, tx.Commit()
}
func (s *Suite) ModelPrefs(id string, models []string, model, notes string, order bool) error {
	sess, e := s.Session(id)
	if e != nil {
		return e
	}
	if sess == nil {
		return fail(404, "Session not found")
	}
	if !order {
		return s.Generation.DB.Exec("INSERT INTO eval_session_models(session_id,model,notes) VALUES(?,?,?) ON CONFLICT(session_id,model) DO UPDATE SET notes=excluded.notes", id, model, notes)
	}
	db, e := s.Generation.DB.DB()
	if e != nil {
		return e
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for i, m := range models {
		if _, e = tx.Exec("INSERT INTO eval_session_models(session_id,model,position) VALUES(?,?,?) ON CONFLICT(session_id,model) DO UPDATE SET position=excluded.position", id, m, i); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *Suite) Matrix(id string) (Object, error) {
	session, e := s.Session(id)
	if e != nil {
		return nil, e
	}
	if session == nil {
		return nil, fail(404, "Session not found")
	}
	set, e := s.GetSet(session.Set)
	var info *SetInfo
	missing := e != nil
	if missing {
		var problem storage.APIError
		if !errors.As(e, &problem) {
			return nil, e
		}
	} else {
		info = &set.SetInfo
	}
	rows := []Object{}
	names := map[string]bool{}
	byHash := map[string][]string{}
	for _, img := range set.Images {
		rows = append(rows, Object{"filename": img.Name, "sha256": img.SHA, "image_url": "/eval-sets/" + url.PathEscape(session.Set) + "/images/" + url.PathEscape(img.Name), "title": nil, "brief": nil})
		names[img.Name] = true
		byHash[img.SHA] = append(byHash[img.SHA], img.Name)
	}
	for _, b := range set.Briefs {
		rows = append(rows, Object{"filename": b.ID, "title": b.Title, "brief": b.Text, "sha256": nil, "image_url": nil})
		names[b.ID] = true
	}
	const cols = "run_id,model,status,total_duration_ms,total_cost_usd,created_at,input_file,input_image_sha256"
	db := s.Generation.DB
	matched, e := db.Query("SELECT "+cols+" FROM runs WHERE eval_session=? ORDER BY created_at DESC,run_id DESC", id)
	if e != nil {
		return nil, e
	}
	type cell struct {
		File  string   `json:"filename"`
		Model string   `json:"model"`
		Runs  []Object `json:"runs"`
	}
	cells := []cell{}
	indexes := map[[2]string]int{}
	first := map[string]string{}
	models := []string{}
	add := func(file string, r Object, source string) {
		m := str(r["model"])
		k := [2]string{file, m}
		i, ok := indexes[k]
		if !ok {
			i = len(cells)
			indexes[k] = i
			cells = append(cells, cell{File: file, Model: m})
		}
		created := str(r["created_at"])
		if _, ok := first[m]; !ok {
			models = append(models, m)
		}
		first[m] = created
		started, err := time.ParseInLocation("2006-01-02T15:04:05", created, time.Local)
		stale := r["status"] == "running" && (err != nil || time.Since(started) > 2*time.Hour)
		cells[i].Runs = append(cells[i].Runs, Object{"run_id": r["run_id"], "status": r["status"], "source": source, "total_duration_ms": r["total_duration_ms"], "total_cost_usd": r["total_cost_usd"], "created_at": created, "is_stale": stale})
	}
	unmatched := 0
	for _, r := range matched {
		f := str(r["input_file"])
		if f != "" && (missing || names[f]) {
			add(f, r, "eval")
		} else {
			unmatched++
		}
	}
	if len(byHash) > 0 {
		// Bind the set as one JSON array so the image count cannot exceed SQLite's parameter limit.
		hashes, e := json.Marshal(slices.Collect(maps.Keys(byHash)))
		if e != nil {
			return nil, e
		}
		ui, e := db.Query("SELECT "+cols+" FROM runs INDEXED BY idx_runs_input_sha WHERE input_image_sha256 IN (SELECT value FROM json_each(?)) AND eval_session IS NULL AND entry_point!='eval' AND created_at>=? ORDER BY created_at DESC,run_id DESC", string(hashes), session.Created)
		if e != nil {
			return nil, e
		}
		for _, r := range ui {
			for _, f := range byHash[str(r["input_image_sha256"])] {
				add(f, r, "ui")
			}
		}
	}
	meta, e := db.Query("SELECT model,position,notes FROM eval_session_models WHERE session_id=?", id)
	if e != nil {
		return nil, e
	}
	notes := map[string]string{}
	pos := map[string]int64{}
	for _, r := range meta {
		m := str(r["model"])
		if _, ok := first[m]; ok && str(r["notes"]) != "" {
			notes[m] = str(r["notes"])
		}
		if p, ok := r["position"].(int64); ok {
			pos[m] = p
		}
	}
	sort.SliceStable(models, func(i, j int) bool {
		x, y := models[i], models[j]
		a, ok := pos[x]
		b, other := pos[y]
		if ok != other {
			return ok
		}
		if a != b {
			return a < b
		}
		return first[x] < first[y]
	})
	defaults := []string{}
	if !missing {
		defaults = generation.CreateDefaults(set.Kind)
	}
	return Object{"session": session, "eval_set": info, "set_missing": missing, "rows": rows, "models": models, "model_notes": notes, "cells": cells, "unmatched_run_count": unmatched, "default_models": defaults}, nil
}
