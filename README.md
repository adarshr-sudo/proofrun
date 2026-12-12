# proofrun

> **The agent's claim of success is not a verifiable artifact.**

**Status: week 1 — the control plane runs tasks and records them. Verification is next.**

What works today: `proofrun up`, `run` (host or docker backend), `sessions`, `logs`; a SQLite record per session; a worktree per session so concurrent runs can't touch each other; TTL enforcement that kills the whole process group.

The docker backend runs as the invoking uid (not root), with `--network none`. Verified by tests: a container cannot reach the network, and files come back owned by you. Builds that need the Go module proxy fail today — that is the phase-4 egress allowlist, and it is the reason the recorder has to capture per-command exit codes rather than the shell's final one.

What does not exist yet: the evidence bundle, `verify`, egress control, secret brokering. Those are phases 2–4 in the [build plan](PLAN.md).

I wrote the problem down before the code, because the problem is the only interesting part so far. If it's wrong, the code would be wasted.

- [Build plan](PLAN.md) — 6 phases, acceptance criteria per phase, architecture decisions
- [Evidence format v0](docs/evidence-v0.md) — the artifact the whole project exists to produce
- [Falsification round](https://github.com/adarshr-sudo/proofrun/issues/1) — what would make me stop

---

## The problem

When an AI agent reports that it fixed a failing build, **the reviewer has no way to independently confirm it.**

The agent ran in a container nobody kept. Its command history lives in a chat log. The tests it says passed may have been edited by the same agent that was asked to make them pass.

So the reviewer picks between two bad options:

1. **Re-do the work** — rebuild the environment, run the suite, compare. 30–60 minutes per pull request.
2. **Merge on trust** — accept the summary, and if it's wrong, ship it.

Both are expensive, and the second one is how a bad change reaches production with nobody able to reconstruct what happened.

Concretely, the failure looks like this:

```
Agent: "Fixed the flaky test. 12 tests passing ✅"
Reviewer: which 12? in what environment? on which commit?
          did it modify the test file to make them pass?
Result:   forty minutes of local setup, or a merge on faith.
```

This caps the value of every agent investment: agent-authored work gets restricted to low-risk tasks, not because the model is weak, but because **the claim can't be checked.**

## Why existing tools don't cover it

| What exists | Why it isn't enough |
|---|---|
| Chat / session transcripts | Record what the agent *said*, not what the machine *did*. Mutable, unsigned |
| CI results | Prove the *merged* code passes, after the fact, possibly in a different environment |
| Agent-attached screenshots and test output | **Agent-reported** evidence — the same trust root as the claim itself |
| SLSA / SBOM / sigstore provenance | Cover build artifacts, not "an agent edited my repo and here's how it was validated" |

The gap is narrow: **nobody records execution from outside the agent, and nobody can replay it.**

## What I propose to build

A sandbox that records a session from *outside* the agent, a bundle that is content-addressed and signed, and a separate verifier that replays it in a fresh sandbox and **fails closed**.

Four properties, each load-bearing:

1. **Recorded outside the agent** — the agent cannot fabricate or omit what it did.
2. **Content-addressed** — every claim points at bytes: repo commit, image digest, lockfile hashes, stdout hashes.
3. **Replayable in a fresh sandbox** — verification works on a different machine, with no agent present.
4. **Fails closed** — any mismatch yields `UNVERIFIED`, never "probably fine."

The user-facing shape:

```bash
$ proofrun run --repo . --task "fix the failing test"
$ proofrun report s_01J...
VERIFIED · commit 4bae5bf2 · image sha256:9f2c… · 3 commands · 12 tests · 0 denied egress · signed

$ proofrun verify s_01J...        # replays it from scratch, anywhere
VERIFIED in 1m52s · exit codes match · test counts match
```

The claim the project will be judged on:

> **Every agent session ends with a signed bundle that a stranger can re-run. If it doesn't reproduce, the work is not done.**

## What this is not

- Not a better coding agent. It runs existing engines (OpenCode, Codex, Claude Code).
- Not a CI replacement. It produces evidence that CI and reviewers can consume.
- Not a SaaS. Single-tenant, self-hosted, `docker compose up`.
- Not a judge of whether the *fix* is good code. It proves *what ran*; humans decide if it's right.

## How I'll know I'm wrong

I'd rather find out now. Any **two** of these being true means this problem is already solved and I should stop:

- Five or more teams say they already have this (a transcript is not a bundle).
- Reviewers say re-running an agent's branch takes them five minutes or less.
- Platform or security teams say nobody has ever asked them what an agent executed.

## If you have this problem

I'd like to know three things. Open an issue or reply:

1. How long does it take you to verify an agent-authored PR today?
2. What do you actually do — re-run it, read the diff closely, or merge on trust?
3. Has security or compliance asked what the agent executed? What did you show them?

## Governance

Apache-2.0. DCO sign-off rather than a CLA. **No open-core, no paid tier, no feature gating — every feature ships in this repository.** A full `GOVERNANCE.md` lands with the first code.

---

*Week 0 of building in public. Next: [the falsification round](https://github.com/adarshr-sudo/proofrun/issues) — ten conversations before any code.*
