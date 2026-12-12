package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Docker runs the task inside a throwaway container.
//
// The repo is mounted at /work and the container runs as a non-root user with
// no docker socket. This is isolation, not yet a security boundary: egress and
// credentials are phase 4. Until then, treat it as "don't trash my laptop",
// not "safe for untrusted code".
type Docker struct {
	// Image is the container image, e.g. golang:1.27.
	Image string
	// User overrides the container user; defaults to the host uid/gid so the
	// worktree is not left root-owned.
	User string
	// DockerBin is the docker executable; defaults to "docker".
	DockerBin string
}

func (d Docker) Name() string { return "docker" }

func (d Docker) Run(ctx context.Context, req Request, out io.Writer) (Result, error) {
	image := req.Image
	if image == "" {
		image = d.Image
	}
	if image == "" {
		return Result{}, fmt.Errorf("docker backend needs an image (--image)")
	}
	bin := d.DockerBin
	if bin == "" {
		bin = "docker"
	}

	// Default to the invoking user so files in the mounted worktree are not
	// left owned by root on the host.
	user := d.User
	if user == "" {
		user = fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	}

	args := dockerArgs(req.Repo, image, user, req.Task)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	setProcessGroup(cmd)

	res := Result{StartedAt: time.Now().UTC()}
	if err := cmd.Start(); err != nil {
		res.EndedAt = time.Now().UTC()
		return res, fmt.Errorf("start docker: %w", err)
	}
	waitErr := cmd.Wait()
	res.EndedAt = time.Now().UTC()

	if ctx.Err() == context.DeadlineExceeded {
		res.Killed = true
		res.ExitCode = -1
		return res, nil
	}
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, fmt.Errorf("docker wait: %w", waitErr)
	}
	res.ExitCode = 0
	return res, nil
}

// dockerArgs is separated so it can be asserted in tests without a daemon.
func dockerArgs(repo, image, user, task string) []string {
	args := []string{
		"run", "--rm",
		"-v", repo + ":/work",
		"-w", "/work",
		"--network", "none", // deny by default; phase 4 adds an allowlisted proxy
		"-e", "HOME=/tmp", // numeric uids rarely have a passwd entry; keep tools happy
	}
	if user != "" {
		args = append(args, "--user", user)
	}
	// Non-login sh: alpine and most minimal images have no bash, and a login
	// shell (-l) re-reads /etc/profile, which resets PATH and loses the
	// image's own ENV (e.g. /usr/local/go/bin in golang images).
	args = append(args, image, "sh", "-c", task)
	return args
}

// HasDocker reports whether a docker CLI with a reachable daemon is available.
func HasDocker(bin string) bool {
	if bin == "" {
		bin = "docker"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version", "--format", "{{.Server.Version}}").CombinedOutput()
	return err == nil && strings.TrimSpace(string(out)) != ""
}
