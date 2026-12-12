// Package runner executes a session's task in some backend.
package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// Request is everything a backend needs to execute one session.
type Request struct {
	SessionID string
	Repo      string // absolute path to the work tree
	Task      string // shell command or agent prompt, backend-specific
	Image     string // optional container image
}

// Result is the outcome of one execution.
type Result struct {
	ExitCode  int
	StartedAt time.Time
	EndedAt   time.Time
	Killed    bool // true when the deadline stopped the process
}

// Runner executes a request and streams combined output to out.
type Runner interface {
	Name() string
	Run(ctx context.Context, req Request, out io.Writer) (Result, error)
}

// Host runs the task directly on the host machine.
//
// This is the phase-0 backend: useful for wiring the control plane, unsafe for
// untrusted agents. The docker backend (docker.go) replaces it for anything
// that matters.
type Host struct {
	// Shell is the interpreter used to run Task. Defaults to bash.
	Shell string
}

func (h Host) Name() string { return "host" }

func (h Host) Run(ctx context.Context, req Request, out io.Writer) (Result, error) {
	shell := h.Shell
	if shell == "" {
		shell = "bash"
	}
	if _, err := os.Stat(req.Repo); err != nil {
		return Result{}, fmt.Errorf("repo %q: %w", req.Repo, err)
	}

	cmd := exec.CommandContext(ctx, shell, "-lc", req.Task)
	cmd.Dir = req.Repo
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Stdin = nil
	// Own process group so a timeout kills children too.
	setProcessGroup(cmd)

	res := Result{StartedAt: time.Now().UTC()}
	err := cmd.Start()
	if err != nil {
		res.EndedAt = time.Now().UTC()
		return res, fmt.Errorf("start: %w", err)
	}

	waitErr := cmd.Wait()
	res.EndedAt = time.Now().UTC()

	if ctx.Err() == context.DeadlineExceeded {
		res.Killed = true
		res.ExitCode = -1
		return res, nil
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, fmt.Errorf("wait: %w", waitErr)
	}
	res.ExitCode = 0
	return res, nil
}
