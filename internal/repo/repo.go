// Package repo provides a warm cache of git repositories and a worktree per
// session, so a session never mutates another session's files.
package repo

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Cache holds bare clones (for remotes) and worktrees (per session).
type Cache struct {
	Root string // e.g. ~/.proofrun/cache
}

// Worktree materialises src at the given commit into a fresh directory.
//
// src may be a local git repository or a remote URL. For remotes the bare
// clone is cached and reused, so the second session on the same repo does not
// re-clone. The returned cleanup removes the worktree (never the cache).
func (c *Cache) Worktree(ctx context.Context, src, sessionID, commit string) (string, func(), error) {
	if c.Root == "" {
		return "", nil, fmt.Errorf("cache root is empty")
	}
	if err := os.MkdirAll(filepath.Join(c.Root, "trees"), 0o755); err != nil {
		return "", nil, fmt.Errorf("cache dir: %w", err)
	}

	gitDir, err := c.ensureRepo(ctx, src)
	if err != nil {
		return "", nil, err
	}

	dest := filepath.Join(c.Root, "trees", sessionID)
	if commit == "" {
		commit = "HEAD"
	}

	add := exec.CommandContext(ctx, "git", "--git-dir", gitDir, "worktree", "add", "--detach", dest, commit)
	if out, err := add.CombinedOutput(); err != nil {
		return "", nil, fmt.Errorf("git worktree add: %w: %s", err, strings.TrimSpace(string(out)))
	}

	cleanup := func() {
		rm := exec.Command("git", "--git-dir", gitDir, "worktree", "remove", "--force", dest)
		if err := rm.Run(); err != nil {
			_ = os.RemoveAll(dest)
		}
	}
	return dest, cleanup, nil
}

// ensureRepo returns a git dir usable as --git-dir for the source.
func (c *Cache) ensureRepo(ctx context.Context, src string) (string, error) {
	if isLocal(src) {
		if _, err := os.Stat(filepath.Join(src, ".git")); err != nil {
			return "", fmt.Errorf("%q is not a git repository", src)
		}
		return filepath.Join(src, ".git"), nil
	}

	bare := filepath.Join(c.Root, key(src)+".git")
	if _, err := os.Stat(bare); err == nil {
		// Warm: fetch only what we need.
		fetch := exec.CommandContext(ctx, "git", "--git-dir", bare, "fetch", "--quiet", "origin", "+refs/heads/*:refs/heads/*")
		if out, err := fetch.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git fetch: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return bare, nil
	}

	clone := exec.CommandContext(ctx, "git", "clone", "--bare", "--quiet", src, bare)
	if out, err := clone.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone --bare: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return bare, nil
}

func isLocal(src string) bool {
	if strings.Contains(src, "://") || strings.HasPrefix(src, "git@") {
		return false
	}
	_, err := os.Stat(src)
	return err == nil
}

func key(src string) string {
	sum := sha1.Sum([]byte(src))
	return hex.EncodeToString(sum[:])[:16]
}
