package runner

import (
	"strings"
	"testing"
)

func TestDockerArgs(t *testing.T) {
	got := dockerArgs("/tmp/repo", "golang:1.27", "501:20", "go test ./...")
	want := []string{
		"run", "--rm",
		"-v", "/tmp/repo:/work",
		"-w", "/work",
		"--network", "none",
		"--user", "501:20",
		"golang:1.27", "bash", "-lc", "go test ./...",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d args, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q, want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

// TestDockerArgsDenyNetworkByDefault is the one property that matters most:
// no session reaches the network until the phase-4 proxy exists.
func TestDockerArgsDenyNetworkByDefault(t *testing.T) {
	args := strings.Join(dockerArgs("/tmp/r", "img", "", "true"), " ")
	if !strings.Contains(args, "--network none") {
		t.Fatalf("docker backend must default to no network, got: %s", args)
	}
	if strings.Contains(args, "--user") {
		t.Log("no user passed: container runs as its default user")
	}
}
