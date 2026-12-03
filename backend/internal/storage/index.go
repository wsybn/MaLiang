package storage

import (
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"screenshot-to-code/backend/internal/assets"
	"screenshot-to-code/backend/internal/config"
	"sync"
	"time"
)

//go:embed schema.sql
var schema string
var RunID = regexp.MustCompile("^run_[0-9]{8}_[0-9]{6}_[0-9a-f]{8}$")
var ReportName = regexp.MustCompile("^prompt_report_([0-9]{8})_([0-9]{6})_([0-9a-f]{8})_t([0-9]+)_([a-z0-9]+)_([A-Za-z0-9.-]+)\\.json$")

type Database struct {
	Config              config.Config
	RunsDir, ReportsDir string
	Snapshots           *Snapshots
	mu                  sync.Mutex
	designMu            sync.Mutex
	connection          *sql.DB
}

func Open(c config.Config) (*Database, error) {
	snapshot, err := NewSnapshots(assets.NewStore(c.Assets, c.AssetBaseURL), c.SnapshotTrustedImageOrigins)
	if err != nil {
		return nil, err
	}
	return &Database{Config: c, RunsDir: filepath.Join(c.LogsDir, "agent_runs"), ReportsDir: filepath.Join(c.LogsDir, "prompt_reports"), Snapshots: snapshot}, nil
}
func (d *Database) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.connection != nil {
		d.connection.Close()
		d.connection = nil
	}
	d.Snapshots.remote.CloseIdleConnections()
}
func (d *Database) HasIndex() bool {
	_, err := os.Stat(filepath.Join(d.RunsDir, "index.db"))
	return err == nil
}
func (d *Database) DB() (*sql.DB, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.connection != nil {
		return d.connection, nil
	}
	if err := os.MkdirAll(d.RunsDir, 0755); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(d.RunsDir, "index.db"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path}
	params := url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(ON)"}, "_txlock": {"immediate"}}
	u.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if err = migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	d.connection = db
	return db, nil
}
func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT name FROM pragma_table_info('runs')")
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, column := range []string{"eval_session", "eval_set", "input_file", "input_image_sha256"} {
		if !existing[column] {
			if _, err = tx.Exec("ALTER TABLE runs ADD COLUMN " + column + " TEXT"); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("CREATE INDEX IF NOT EXISTS idx_runs_eval_session ON runs(eval_session); CREATE INDEX IF NOT EXISTS idx_runs_input_sha ON runs(input_image_sha256)"); err != nil {
		return err
	}
	return tx.Commit()
}
func rowsToMaps(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(names))
		ptr := make([]any, len(values))
		for i := range ptr {
			ptr[i] = &values[i]
		}
		if err := rows.Scan(ptr...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, k := range names {
			row[k] = values[i]
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
func (d *Database) Query(query string, args ...any) ([]map[string]any, error) {
	db, err := d.DB()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return rowsToMaps(rows)
}
func (d *Database) Exec(query string, args ...any) error {
	db, err := d.DB()
	if err != nil {
		return err
	}
	_, err = db.Exec(query, args...)
	return err
}
func Size(dir string) int64 {
	var sum int64
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if st, e := entry.Info(); e == nil {
				sum += st.Size()
			}
		}
		return nil
	})
	return sum
}
func Timestamp(t time.Time) string { return t.Format("2006-01-02T15:04:05") }

type APIError struct {
	Status  int
	Message string
}

func (e APIError) Error() string { return e.Message }
func HTTPError(err error) (int, string) {
	var app APIError
	if errors.As(err, &app) {
		return app.Status, app.Message
	}
	return 500, "Internal Server Error"
}
