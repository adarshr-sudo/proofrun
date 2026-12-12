# Build plan

**v0.1 goal:** one command runs a task in a sandbox, records it from outside the agent, and a second command replays it on a different machine and says `VERIFIED` or `UNVERIFIED`.

Everything else waits. If v0.1 does that, the claim in the README is true.

Legend: **P0** = blocks the demo · **P1** = needed for launch · **P2** = after launch.

---

## Phases

| Phase | Weeks | Deliverable | Priority |
|---|---|---|---|
| 0 | 1–2 | Skeleton: CLI, control plane, SQLite, `proofrun up` | P0 |
| 1 | 3–4 | Sandbox runner: repo cache, worktree per session, lifecycle, budget | P0 |
| 2 | 5–6 | **Recorder**: commands, exit codes, hashes, egress, artifacts | P0 |
| 3 | 7–8 | **`verify`**: replay in a fresh sandbox, divergence classification | P0 |
| 4 | 9–10 | Posture: egress proxy + secret broker | P0 |
| 5 | 11–13 | Engine adapter (OpenCode) + eval harness | P1 |
| 6 | 14–16 | Launch: signing, docs, demo video, release | P1 |

**Time budget:** 6–8 h/week → ~100 h for v0.1. If a phase overruns by 50%, cut its P1 items rather than extending the phase.

---

## Phase 0 — Skeleton (weeks 1–2)

**Build**
- Go module, `cmd/proofrun` (cobra: `up`, `run`, `sessions`, `logs`).
- Control plane: `net/http` + SQLite (`mattn/go-sqlite3` or pure-Go `modernc.org/sqlite`), one table per concept: `sessions`, `events`.
- `docker compose up` runs the control plane; CLI talks to `localhost:7766`.
- `make demo` → starts everything, runs one hardcoded echo session, prints the record.

**Acceptance**
- [x] Fresh machine: `docker compose up -d && proofrun run --repo . --task "echo hi"` produces a session record with a start/end time and exit code.
- [x] Killing the control plane mid-session leaves the session marked `running` with a recorded heartbeat gap (no silent corruption).
- [x] `proofrun sessions` lists past sessions from SQLite.

**Deliberately not yet:** real isolation, real recording, any agent.

---

## Phase 1 — Sandbox runner (weeks 3–4)

**Build**
- Repo cache: one bare clone per repo URL under `~/.proofrun/cache`, `git worktree` per session.
- Sandbox: Docker container from a base image, repo mounted at `/work`, non-root user, no docker socket.
- Lifecycle: `queued → running → succeeded | failed | killed`, TTL and wall-clock budget enforced by the control plane.
- Log capture: stdout/stderr to files, streamed to the CLI.

**Acceptance**
- [x] A real repo runs a Go build in a sandbox and the result is captured (stdlib-only: module downloads need phase 4)
- [x] TTL kill works: `--ttl 20s` on a `sleep 120` task ends in `killed` with the right reason.
- [x] Second session on the same repo starts from the cache (no re-clone) — verified by timing.

---

## Phase 2 — Recorder (weeks 5–6) — *the core*

**Build**
- `proofrun-exec`: a shim inside the sandbox that runs each command, capturing argv, cwd, exit code, stdout hash, duration, and a normalized output hash (timestamps/paths stripped).
- Container supervisor (PID 1) that records: image digest, env whitelist, filesystem diff at the end (`git status --porcelain` + `git diff` hash), and every write path outside `/work`.
- Egress events, once Phase 4 exists, land in the same record.
- Emit `bundle.json` + artifacts; content-address the bundle by its own hash.

**Acceptance**
- [ ] `bundle.json` validates against [docs/evidence-v0.md](../docs/evidence-v0.md).
- [ ] Changing one command's output changes the bundle hash — tamper test.
- [ ] An agent that writes outside `/work` is visible in the filesystem diff.
- [ ] Recording is not written by the agent's process; a test proves the shim is the parent of every recorded command.

---

## Phase 3 — `verify` (weeks 7–8)

**Build**
- `proofrun verify <session>`: fresh sandbox, pull image by digest (fail if unavailable), checkout the exact commit, replay commands in order, compare.
- Divergence classification, not a single boolean:
  - `MATCH` — exit code and normalized hash equal
  - `NONDETERMINISTIC` — same exit, different raw hash, equal normalized hash (timings, paths, ports)
  - `DIVERGE` — different exit code, or normalized hash differs
  - `UNVERIFIABLE` — commit/digest/artifact missing
- Exit codes: 0 verified, 1 diverge, 2 unverifiable, 3 nondeterministic-only.
- `--strict`: treat `NONDETERMINISTIC` as failure.

**Acceptance**
- [ ] A recorded session verifies on a *different machine* with no network except the allowlist.
- [ ] Commit changed → exit 2, message `UNVERIFIABLE: commit mismatch`.
- [ ] A flaky test (deliberate `rand`) yields `NONDETERMINISTIC`, not `DIVERGE`.
- [ ] A hand-edited bundle fails signature/self-hash verification.

---

## Phase 4 — Posture (weeks 9–10)

**Build**
- Egress proxy (start with a small Go forward proxy; Envoy only if SNI/DNS policy gets complex). Deny by default; allowlist by host from the session spec; log allow/deny per host with byte counts.
- Secret broker: the proxy injects `Authorization` for allowlisted hosts. The sandbox receives `GITHUB_TOKEN=""` and a proxy address. Nothing sensitive in env, nothing in the image.
- DNS pinning: resolve through the proxy; refuse hosts not on the allowlist.
- `proofrun report` shows the egress table.

**Acceptance**
- [ ] `curl https://evil.example` inside a session is denied and appears in the egress log with a reason.
- [ ] A test asserts the env inside the sandbox has no non-empty secret variables.
- [ ] `git push` through the proxy succeeds for an allowlisted host and uses the brokered token.
- [ ] Threat model documented, including what is *not* protected (kernel escapes, agent with root).

---

## Phase 5 — Engine adapter + evals (weeks 11–13)

**Build**
- Adapter interface: `Start(task)`, `Events()`, `Stop()`. First implementation drives the OpenCode CLI.
- Eval harness: 15 tasks (5 easy, 5 medium, 5 nasty) in a pinned repo, each with a failing command and an expected outcome.
- `proofrun eval` → pass rate, plus **reproduction rate** (how many passing sessions also verified).

**Acceptance**
- [ ] A real CI failure is fixed end-to-end by the adapter, and its session verifies.
- [ ] Eval table printed and committed to `docs/eval-results.md`, with the date and commit.
- [ ] Reproduction rate reported separately from pass rate.

---

## Phase 6 — Launch (weeks 14–16)

- Sigstore signing of bundles (`cosign sign-blob`) and `verify --key`.
- Docs: quickstart in under 60 seconds, threat model, "how verification works" with a worked example.
- 3-minute demo: red CI → run → verify → egress denial → signed report.
- Release v0.1.0, GitHub Action wrapper, Homebrew tap.

---

## Architecture decisions (recorded now, so they don't drift)

| # | Decision | Why | Revisit when |
|---|---|---|---|
| 1 | Go for CLI + control plane | Single static binary, no runtime to install | never |
| 2 | SQLite before Postgres | Zero-ops, correct for single-node | multi-user server |
| 3 | Docker before gVisor/microVM | Fastest path to a demo; posture comes from egress/secrets, not just isolation | a security review demands it |
| 4 | Filesystem CAS before S3 | `verify` must work offline | bundles leave the machine |
| 5 | Recording via shim + supervisor, not agent cooperation | The agent must not be able to lie | never — this is the premise |
| 6 | Replay compares normalized hashes | Flaky output (ports, timings) would drown real divergences | if normalization hides a real failure |

## Risks

| Risk | Mitigation |
|---|---|
| Determinism is harder than expected | Classify instead of boolean; strict mode for CI |
| Agent bypasses the shim | Run it non-root, no docker socket, supervisor is PID 1; document the gap |
| Scope creep into "agent platform" | The README's non-goals list is the contract; PRs that add a UI get closed |
| macOS vs Linux differences | Develop against Linux containers (Colima/Lima); never claim host-native support |
| Nobody uses it | v0.1 is small enough to finish; attention comes after the demo, not before |

## Definition of done for v0.1.0

- [ ] `docker compose up` + `proofrun run` + `proofrun verify` works from a clean checkout
- [ ] Verification succeeds on a second machine
- [ ] Egress denial and secret brokering demonstrated in the demo
- [ ] The bundle schema is documented and versioned (`evidence/v0`)
- [ ] README's claim is literally true
