BEGIN TRANSACTION;
CREATE TABLE eval_session_models (
  session_id TEXT NOT NULL,
  model      TEXT NOT NULL,
  position   INTEGER,
  notes      TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (session_id, model)
);
CREATE TABLE eval_sessions (
  session_id TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  eval_set   TEXT NOT NULL,
  created_at TEXT NOT NULL,
  is_active  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE llm_calls (
  run_id       TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  step         INTEGER NOT NULL,
  started_at   TEXT,
  duration_ms  INTEGER,
  thinking_ms  INTEGER,
  time_to_first_delta_ms INTEGER,
  input_tokens INTEGER,
  output_tokens INTEGER,
  cache_read_tokens INTEGER,
  cache_write_tokens INTEGER,
  total_tokens INTEGER,
  cost_usd     REAL,
  num_tool_calls INTEGER,
  PRIMARY KEY (run_id, step)
);
CREATE TABLE runs (
  run_id            TEXT PRIMARY KEY,
  generation_id     TEXT NOT NULL,
  variant_index     INTEGER NOT NULL,
  entry_point       TEXT NOT NULL,
  provider          TEXT,
  model             TEXT,
  api_model_name    TEXT,
  stack             TEXT,
  input_mode        TEXT,
  generation_type   TEXT,
  status            TEXT NOT NULL DEFAULT 'running',
  error             TEXT,
  created_at        TEXT NOT NULL,
  completed_at      TEXT,
  total_duration_ms INTEGER,
  llm_time_ms       INTEGER,
  tool_time_ms      INTEGER,
  num_llm_calls     INTEGER NOT NULL DEFAULT 0,
  num_tool_calls    INTEGER NOT NULL DEFAULT 0,
  input_tokens      INTEGER,
  output_tokens     INTEGER,
  cache_read_tokens INTEGER,
  cache_write_tokens INTEGER,
  total_tokens      INTEGER,
  total_cost_usd    REAL,
  has_unpriced_calls INTEGER NOT NULL DEFAULT 0,
  run_dir           TEXT NOT NULL,
  size_bytes        INTEGER);
INSERT INTO "runs" VALUES('run_20260101_120000_aabbccdd','gen_fixture',0,'websocket',NULL,NULL,NULL,NULL,NULL,NULL,'completed',NULL,'2026-01-01T12:00:00',NULL,NULL,NULL,NULL,0,0,NULL,NULL,NULL,NULL,NULL,NULL,0,'run_20260101_120000_aabbccdd',NULL);
CREATE INDEX idx_runs_generation ON runs(generation_id);
CREATE INDEX idx_runs_created ON runs(created_at);
CREATE UNIQUE INDEX idx_eval_sessions_active
  ON eval_sessions(is_active) WHERE is_active = 1;
COMMIT;
