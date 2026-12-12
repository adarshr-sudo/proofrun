// Command proofrun runs tasks in a sandbox and records what happened.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/adarshr-sudo/proofrun/internal/api"
	"github.com/adarshr-sudo/proofrun/internal/repo"
	"github.com/adarshr-sudo/proofrun/internal/runner"
	"github.com/adarshr-sudo/proofrun/internal/store"
)

const version = "0.1.0-dev"

var (
	flagAddr = "http://127.0.0.1:7766"
	flagData = ""
)

func main() {
	if err := root().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func dataDir() string {
	if flagData != "" {
		return flagData
	}
	if v := os.Getenv("PROOFRUN_DATA"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".proofrun"
	}
	return filepath.Join(home, ".proofrun")
}

func root() *cobra.Command {
	c := &cobra.Command{
		Use:           "proofrun",
		Short:         "Run a task in a sandbox and record it so it can be replayed",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	c.PersistentFlags().StringVar(&flagAddr, "addr", envOr("PROOFRUN_ADDR", "http://127.0.0.1:7766"), "control plane address")
	c.PersistentFlags().StringVar(&flagData, "data", "", "data directory (default ~/.proofrun)")

	c.AddCommand(upCmd(), runCmd(), sessionsCmd(), logsCmd(), versionCmd())
	return c
}

func upCmd() *cobra.Command {
	var listen string
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Start the control plane",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := store.Open(dataDir())
			if err != nil {
				return err
			}
			defer st.Close()

			srv := &api.Server{
				Store:      st,
				Cache:      &repo.Cache{Root: filepath.Join(dataDir(), "cache")},
				DefaultTTL: 5 * time.Minute,
				RunnerFor: func(backend, image string) (runner.Runner, error) {
					switch backend {
					case "", "host":
						return runner.Host{}, nil
					case "docker":
						if !runner.HasDocker("") {
							return nil, fmt.Errorf("docker backend requested but no docker daemon is reachable")
						}
						return runner.Docker{Image: image}, nil
					default:
						return nil, fmt.Errorf("unknown backend %q (want host or docker)", backend)
					}
				},
			}

			fmt.Printf("proofrun control plane on %s  (data: %s)\n", listen, dataDir())
			httpSrv := &http.Server{
				Addr:              listen,
				Handler:           srv.Handler(),
				ReadHeaderTimeout: 10 * time.Second,
			}
			return httpSrv.ListenAndServe()
		},
	}
	cmd.Flags().StringVar(&listen, "listen", ":7766", "address to listen on")
	return cmd
}

func runCmd() *cobra.Command {
	var (
		repoPath string
		task     string
		backend  string
		image    string
		ttl      int
	)
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a task and record it",
		RunE: func(_ *cobra.Command, _ []string) error {
			abs, err := filepath.Abs(repoPath)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(map[string]any{
				"repo": abs, "task": task, "backend": backend,
				"image": image, "ttl_seconds": ttl,
			})
			resp, err := http.Post(flagAddr+"/v1/sessions", "application/json", bytes.NewReader(body))
			if err != nil {
				return fmt.Errorf("control plane unreachable at %s — is `proofrun up` running? (%w)", flagAddr, err)
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("%s: %s", resp.Status, bytes.TrimSpace(raw))
			}

			var s struct {
				ID       string `json:"id"`
				Status   string `json:"status"`
				ExitCode *int   `json:"exit_code"`
				Task     string `json:"task"`
				Backend  string `json:"backend"`
				Error    string `json:"error"`
			}
			if err := json.Unmarshal(raw, &s); err != nil {
				return err
			}

			exit := "-"
			if s.ExitCode != nil {
				exit = fmt.Sprintf("%d", *s.ExitCode)
			}
			fmt.Printf("%s  %s  exit=%s  backend=%s\n", s.ID, s.Status, exit, s.Backend)
			if s.Error != "" {
				fmt.Printf("reason: %s\n", s.Error)
			}

			logs, err := fetchLogs(s.ID)
			if err == nil && len(bytes.TrimSpace(logs)) > 0 {
				fmt.Println("--- log ---")
				fmt.Print(tail(logs, 40))
			}
			if s.Status != store.StatusSucceeded {
				os.Exit(1)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&repoPath, "repo", ".", "repository path or remote URL")
	cmd.Flags().StringVar(&task, "task", "", "command to run (required)")
	cmd.Flags().StringVar(&backend, "backend", "host", "host or docker")
	cmd.Flags().StringVar(&image, "image", "", "container image (docker backend)")
	cmd.Flags().IntVar(&ttl, "ttl", 300, "seconds before the task is killed")
	_ = cmd.MarkFlagRequired("task")
	return cmd
}

func sessionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sessions",
		Short: "List recent sessions",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, err := get(flagAddr + "/v1/sessions")
			if err != nil {
				return err
			}
			var list []struct {
				ID        string    `json:"id"`
				CreatedAt time.Time `json:"created_at"`
				Status    string    `json:"status"`
				Backend   string    `json:"backend"`
				ExitCode  *int      `json:"exit_code"`
				Task      string    `json:"task"`
			}
			if err := json.Unmarshal(raw, &list); err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("no sessions yet")
				return nil
			}
			fmt.Printf("%-16s %-10s %-7s %-8s %s\n", "ID", "STATUS", "EXIT", "BACKEND", "TASK")
			for _, s := range list {
				exit := "-"
				if s.ExitCode != nil {
					exit = fmt.Sprintf("%d", *s.ExitCode)
				}
				fmt.Printf("%-16s %-10s %-7s %-8s %s\n", s.ID, s.Status, exit, s.Backend, truncate(s.Task, 50))
			}
			return nil
		},
	}
}

func logsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logs <session-id>",
		Short: "Print a session's log",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			b, err := fetchLogs(args[0])
			if err != nil {
				return err
			}
			fmt.Print(string(b))
			return nil
		},
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("proofrun %s\n", version)
		},
	}
}

func fetchLogs(id string) ([]byte, error) {
	return get(fmt.Sprintf("%s/v1/sessions/%s/logs", flagAddr, id))
}

func get(url string) ([]byte, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("control plane unreachable at %s (%w)", flagAddr, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", resp.Status, bytes.TrimSpace(b))
	}
	return b, nil
}

func tail(b []byte, n int) string {
	lines := bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n"))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return string(bytes.Join(lines, []byte("\n"))) + "\n"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
