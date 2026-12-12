package runner

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

func TestHostRunsTask(t *testing.T) {
	var out bytes.Buffer
	res, err := Host{}.Run(context.Background(), Request{
		Repo: t.TempDir(), Task: "echo ok",
	}, &out)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, want 0", res.ExitCode)
	}
	if !bytes.Contains(out.Bytes(), []byte("ok")) {
		t.Fatalf("output = %q, want it to contain ok", out.String())
	}
}

func TestHostNonZeroExit(t *testing.T) {
	res, err := Host{}.Run(context.Background(), Request{Repo: t.TempDir(), Task: "exit 7"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("exit = %d, want 7", res.ExitCode)
	}
}

// TestHostTTLKillsProcessGroup checks both that the deadline fires and that
// children are killed: `sh -c 'sleep' &` would survive a naive kill.
func TestHostTTLKillsProcessGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	res, err := Host{}.Run(ctx, Request{Repo: t.TempDir(), Task: "sleep 5 & wait"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !res.Killed {
		t.Fatalf("expected Killed=true, got %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("kill took %s, process group probably survived", elapsed)
	}
}

func TestHostMissingRepo(t *testing.T) {
	_, err := Host{}.Run(context.Background(), Request{
		Repo: "/nonexistent/definitely/not/here", Task: "true",
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected an error for a missing repo")
	}
	if !os.IsNotExist(err) && !bytes.Contains([]byte(err.Error()), []byte("no such file")) {
		t.Logf("error type is wrapped: %v", err)
	}
}
