package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "initial")
	return dir
}

func TestWorktreeIsIsolatedPerSession(t *testing.T) {
	src := gitRepo(t)
	c := &Cache{Root: filepath.Join(t.TempDir(), "cache")}

	p1, clean1, err := c.Worktree(context.Background(), src, "s_one", "")
	if err != nil {
		t.Fatalf("worktree one: %v", err)
	}
	defer clean1()

	p2, clean2, err := c.Worktree(context.Background(), src, "s_two", "")
	if err != nil {
		t.Fatalf("worktree two: %v", err)
	}
	defer clean2()

	if p1 == p2 {
		t.Fatal("two sessions shared a worktree")
	}
	for _, p := range []string{p1, p2} {
		if _, err := os.Stat(filepath.Join(p, "hello.txt")); err != nil {
			t.Fatalf("%s missing hello.txt: %v", p, err)
		}
	}

	// A change in one worktree must not appear in the other.
	if err := os.WriteFile(filepath.Join(p1, "hello.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(p2, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hi\n" {
		t.Fatalf("worktrees are not isolated: %q", b)
	}
}

func TestWorktreeCleanupRemovesDirectory(t *testing.T) {
	src := gitRepo(t)
	c := &Cache{Root: filepath.Join(t.TempDir(), "cache")}

	p, cleanup, err := c.Worktree(context.Background(), src, "s_gone", "")
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	cleanup()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists after cleanup: %v", err)
	}
}

func TestNonGitDirectoryIsRejected(t *testing.T) {
	c := &Cache{Root: filepath.Join(t.TempDir(), "cache")}
	if _, _, err := c.Worktree(context.Background(), t.TempDir(), "s_bad", ""); err == nil {
		t.Fatal("expected an error for a non-git directory")
	}
}
