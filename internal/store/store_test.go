package store_test

import (
	"testing"

	"github.com/adarshr-sudo/proofrun/internal/store"
)

func TestCreateGetFinish(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	s := &store.Session{
		ID: "s_test1", Repo: "/tmp/repo", Task: "echo hi",
		Backend: "host", Status: store.StatusQueued, TTLSeconds: 60,
	}
	if err := st.Create(s); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.Start(s.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	code := 0
	if err := st.Finish(s.ID, store.StatusSucceeded, &code, ""); err != nil {
		t.Fatalf("finish: %v", err)
	}

	got, err := st.Get(s.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != store.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", got.Status)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("exit code = %v, want 0", got.ExitCode)
	}
	if got.StartedAt == nil || got.EndedAt == nil {
		t.Fatal("expected started_at and ended_at to be set")
	}

	list, err := st.List(10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].ID != s.ID {
		t.Fatalf("list = %+v, want the one session", list)
	}
}

func TestGetMissing(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	if _, err := st.Get("s_nope"); err != store.ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestEventsOrdered(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	if err := st.Create(&store.Session{ID: "s_e", Repo: "/tmp", Task: "x", Backend: "host", Status: store.StatusQueued}); err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, k := range []string{"start", "stdout", "finish"} {
		if err := st.AddEvent("s_e", k, ""); err != nil {
			t.Fatalf("add event: %v", err)
		}
	}
	ev, err := st.Events("s_e")
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(ev) != 3 {
		t.Fatalf("got %d events, want 3", len(ev))
	}
	if ev[0].Kind != "start" || ev[2].Kind != "finish" {
		t.Fatalf("events out of order: %+v", ev)
	}
}
