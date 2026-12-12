// Package api is the proofrun control plane: sessions in, recorded results out.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/adarshr-sudo/proofrun/internal/repo"
	"github.com/adarshr-sudo/proofrun/internal/runner"
	"github.com/adarshr-sudo/proofrun/internal/store"
)

// Server wires storage, the repo cache and the runner backends together.
type Server struct {
	Store      *store.Store
	Cache      *repo.Cache
	DefaultTTL time.Duration
	// RunnerFor selects a backend by name; overridable in tests.
	RunnerFor func(backend, image string) (runner.Runner, error)
}

// Handler returns the routed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/sessions", s.createSession)
	mux.HandleFunc("GET /v1/sessions", s.listSessions)
	mux.HandleFunc("GET /v1/sessions/{id}", s.getSession)
	mux.HandleFunc("GET /v1/sessions/{id}/logs", s.getLogs)
	return mux
}

type createRequest struct {
	Repo       string `json:"repo"`
	Task       string `json:"task"`
	Backend    string `json:"backend"`
	Image      string `json:"image"`
	TTLSeconds int    `json:"ttl_seconds"`
	Commit     string `json:"commit"`
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Task) == "" {
		writeErr(w, http.StatusBadRequest, "task is required")
		return
	}
	if req.Backend == "" {
		req.Backend = "host"
	}
	ttl := s.DefaultTTL
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}

	rn, err := s.RunnerFor(req.Backend, req.Image)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	id := newID()
	// Work in a cached worktree when the source is a git repo, otherwise in
	// the given directory (phase-0 convenience for ad-hoc tasks).
	workdir := req.Repo
	cleanup := func() {}
	if req.Repo != "" {
		if wt, cl, err := s.Cache.Worktree(r.Context(), req.Repo, id, req.Commit); err == nil {
			workdir, cleanup = wt, cl
		} else if !errors.Is(err, os.ErrNotExist) {
			// Not a git repo: fall through to using the path directly.
			if _, statErr := os.Stat(req.Repo); statErr != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}
	defer cleanup()

	sess := &store.Session{
		ID: id, Repo: req.Repo, Task: req.Task, Backend: req.Backend,
		Image: req.Image, Status: store.StatusQueued, TTLSeconds: int(ttl.Seconds()),
	}
	if err := s.Store.Create(sess); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	logPath := s.Store.LogPath(id)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	lf, err := os.Create(logPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer lf.Close()

	_ = s.Store.Start(id)
	_ = s.Store.AddEvent(id, "start", fmt.Sprintf("backend=%s ttl=%s workdir=%s", rn.Name(), ttl, workdir))

	ctx, cancel := context.WithTimeout(r.Context(), ttl)
	defer cancel()

	res, runErr := rn.Run(ctx, runner.Request{
		SessionID: id, Repo: workdir, Task: req.Task, Image: req.Image,
	}, io.MultiWriter(lf, os.Stderr))

	status := store.StatusSucceeded
	errMsg := ""
	if res.Killed {
		status = store.StatusKilled
		errMsg = fmt.Sprintf("killed after %s", ttl)
	} else if runErr != nil {
		status = store.StatusFailed
		errMsg = runErr.Error()
	} else if res.ExitCode != 0 {
		status = store.StatusFailed
		errMsg = fmt.Sprintf("exit %d", res.ExitCode)
	}

	exit := res.ExitCode
	if err := s.Store.Finish(id, status, &exit, errMsg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.Store.AddEvent(id, "finish", fmt.Sprintf("status=%s exit=%d err=%s", status, exit, errMsg))

	out, _ := s.Store.Get(id)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.List(100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []store.Session{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.Store.Get(id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	events, _ := s.Store.Events(id)
	writeJSON(w, http.StatusOK, map[string]any{"session": sess, "events": events})
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.Store.Get(id); errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	f, err := os.Open(s.Store.LogPath(id))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no log for this session")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.Copy(w, f)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "s_" + hex.EncodeToString(b)
}
