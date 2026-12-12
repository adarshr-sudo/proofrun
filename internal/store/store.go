// Package store persists sessions and their events in SQLite.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Session is one agent task execution.
type Session struct {
	ID         string     `json:"id"`
	CreatedAt  time.Time  `json:"created_at"`
	Repo       string     `json:"repo"`
	Task       string     `json:"task"`
	Backend    string     `json:"backend"`
	Image      string     `json:"image,omitempty"`
	Status     string     `json:"status"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	TTLSeconds int        `json:"ttl_seconds"`
	Error      string     `json:"error,omitempty"`
}

// Session statuses.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusKilled    = "killed"
)

// Event is anything worth recording that happened during a session.
type Event struct {
	ID        int64     `json:"id"`
	SessionID string    `json:"session_id"`
	TS        time.Time `json:"ts"`
	Kind      string    `json:"kind"`
	Data      string    `json:"data"`
}

// Store is the session database plus the directory holding logs.
type Store struct {
	db  *sql.DB
	dir string
}

// Open creates (or opens) a store rooted at dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "proofrun.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1) // modernc/sqlite is happiest with a single writer

	s := &Store{db: db, dir: dir}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS sessions (
	id          TEXT PRIMARY KEY,
	created_at  TEXT NOT NULL,
	repo        TEXT NOT NULL,
	task        TEXT NOT NULL,
	backend     TEXT NOT NULL,
	image       TEXT NOT NULL DEFAULT '',
	status      TEXT NOT NULL,
	exit_code   INTEGER,
	started_at  TEXT,
	ended_at    TEXT,
	ttl_seconds INTEGER NOT NULL DEFAULT 0,
	error       TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS events (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL REFERENCES sessions(id),
	ts         TEXT NOT NULL,
	kind       TEXT NOT NULL,
	data       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS events_session ON events(session_id, id);
CREATE INDEX IF NOT EXISTS sessions_created ON sessions(created_at DESC);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

// Create inserts a new session. CreatedAt is set if zero.
func (s *Store) Create(x *Session) error {
	if x.CreatedAt.IsZero() {
		x.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(
		`INSERT INTO sessions (id, created_at, repo, task, backend, image, status, ttl_seconds)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		x.ID, x.CreatedAt.Format(time.RFC3339Nano), x.Repo, x.Task, x.Backend, x.Image, x.Status, x.TTLSeconds,
	)
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// Start marks a session running.
func (s *Store) Start(id string) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(`UPDATE sessions SET status=?, started_at=? WHERE id=?`,
		StatusRunning, now.Format(time.RFC3339Nano), id)
	return err
}

// Finish records the terminal state of a session.
func (s *Store) Finish(id, status string, exitCode *int, errMsg string) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(`UPDATE sessions SET status=?, exit_code=?, ended_at=?, error=? WHERE id=?`,
		status, exitCode, now.Format(time.RFC3339Nano), errMsg, id)
	return err
}

// AddEvent appends an event to a session.
func (s *Store) AddEvent(sessionID, kind, data string) error {
	_, err := s.db.Exec(`INSERT INTO events (session_id, ts, kind, data) VALUES (?, ?, ?, ?)`,
		sessionID, time.Now().UTC().Format(time.RFC3339Nano), kind, data)
	return err
}

// List returns the most recent sessions, newest first.
func (s *Store) List(limit int) ([]Session, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(
		`SELECT id, created_at, repo, task, backend, image, status, exit_code, started_at, ended_at, ttl_seconds, error
		 FROM sessions ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var (
			x                       Session
			created, started, ended sql.NullString
			exitCode                sql.NullInt64
		)
		if err := rows.Scan(&x.ID, &created, &x.Repo, &x.Task, &x.Backend, &x.Image, &x.Status,
			&exitCode, &started, &ended, &x.TTLSeconds, &x.Error); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		x.CreatedAt, _ = time.Parse(time.RFC3339Nano, created.String)
		if started.Valid {
			t, _ := time.Parse(time.RFC3339Nano, started.String)
			x.StartedAt = &t
		}
		if ended.Valid {
			t, _ := time.Parse(time.RFC3339Nano, ended.String)
			x.EndedAt = &t
		}
		if exitCode.Valid {
			c := int(exitCode.Int64)
			x.ExitCode = &c
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Get returns one session, or ErrNotFound.
func (s *Store) Get(id string) (*Session, error) {
	list, err := s.List(10000)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// Events returns a session's events in order.
func (s *Store) Events(id string) ([]Event, error) {
	rows, err := s.db.Query(`SELECT id, session_id, ts, kind, data FROM events WHERE session_id=? ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("events: %w", err)
	}
	defer rows.Close()

	var out []Event
	for rows.Next() {
		var e Event
		var ts string
		if err := rows.Scan(&e.ID, &e.SessionID, &ts, &e.Kind, &e.Data); err != nil {
			return nil, err
		}
		e.TS, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

// LogPath returns the log file path for a session.
func (s *Store) LogPath(id string) string {
	return filepath.Join(s.dir, "logs", id+".log")
}

// ErrNotFound is returned when a session does not exist.
var ErrNotFound = errors.New("session not found")
