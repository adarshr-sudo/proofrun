package runner

import (
	"bytes"
	"fmt"
	"os"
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
		"-e", "HOME=/tmp",
		"--user", "501:20",
		"golang:1.27", "sh", "-c", "go test ./...",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d args, want %d:\n got: %v\nwant: %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q, want %q\n got: %v\nwant: %v", i, got[i], want[i], got, want)
		}
	}
}

// The docker backend must never give a session the network before phase 4
// exists. This is the property the whole security story rests on.
func TestDockerArgsDenyNetworkByDefault(t *testing.T) {
	args := strings.Join(dockerArgs("/tmp/r", "img", "501:20", "true"), " ")
	if !strings.Contains(args, "--network none") {
		t.Fatalf("docker backend must default to no network, got: %s", args)
	}
}

func TestDockerArgsAlwaysSetUser(t *testing.T) {
	args := strings.Join(dockerArgs("/tmp/r", "img", "501:20", "true"), " ")
	if !strings.Contains(args, "--user 501:20") {
		t.Fatalf("expected --user to be set, got: %s", args)
	}
}

// TestDockerRunIntegration executes a real container. Skipped when no daemon
// is reachable, so CI without docker stays green.
func TestDockerRunIntegration(t *testing.T) {
	if !HasDocker("") {
		t.Skip("no docker daemon reachable")
	}

	var out bytes.Buffer
	res, err := Docker{Image: "alpine:3.21"}.Run(t.Context(), Request{
		Repo: t.TempDir(),
		Task: "echo inside-container && id -u",
	}, &out)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, output:\n%s", res.ExitCode, out.String())
	}
	if !strings.Contains(out.String(), "inside-container") {
		t.Fatalf("missing output, got:\n%s", out.String())
	}

	// The container must run as the invoking user, not root: otherwise the
	// mounted worktree comes back root-owned.
	wantUID := fmt.Sprintf("%d", os.Getuid())
	if !strings.Contains(out.String(), wantUID) {
		t.Fatalf("container did not run as uid %s, output:\n%s", wantUID, out.String())
	}
}

// TestDockerIntegrationNoNetwork proves a session cannot reach the internet.
func TestDockerIntegrationNoNetwork(t *testing.T) {
	if !HasDocker("") {
		t.Skip("no docker daemon reachable")
	}

	var out bytes.Buffer
	res, err := Docker{Image: "alpine:3.21"}.Run(t.Context(), Request{
		Repo: t.TempDir(),
		// busybox wget: exits non-zero and prints a DNS/route error when offline
		Task: "wget -T 3 -q -O /dev/null https://example.com && echo NETWORK_REACHABLE || echo NETWORK_BLOCKED",
	}, &out)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, output:\n%s", res.ExitCode, out.String())
	}
	if !strings.Contains(out.String(), "NETWORK_BLOCKED") {
		t.Fatalf("expected the container to be offline, got:\n%s", out.String())
	}
}
