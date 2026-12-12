# Evidence bundle — format v0

The whole project rests on this file, so the schema is specified before the code.

**Version:** `evidence/v0` · **Immutable:** a bundle is never edited; a re-run produces a new bundle · **Content-addressed:** the bundle's own SHA-256 (canonical JSON, no signature field) is its identity.

## Why it looks like this

| Field group | Exists because |
|---|---|
| `subject` | Claims must be tied to a commit, not a branch |
| `environment` | "It passed on my machine" is the problem being solved |
| `commands[]` | The agent's claim is a list of commands and results; record them |
| `filesystem` | An agent can change anything outside the diff |
| `egress[]` | Isolation without egress control is theatre |
| `secrets` | The proof that no credential was in reach |
| `signature` | Tamper evidence |

## Schema

```jsonc
{
  "schema": "evidence/v0",
  "bundle_id": "sha256:9f2c...",          // sha256 of canonical JSON without this field
  "created_at": "2026-12-12T10:04:48Z",
  "producer": {
    "tool": "proofrun",
    "version": "0.1.0"
  },

  "subject": {
    "repo": "https://github.com/acme/api",
    "commit": "4bae5bf2ec6c01f1516a1e52aef780802966dc3a",
    "branch": "main",
    "dirty": false                          // true => unverifiable
  },

  "task": {
    "prompt": "fix the failing test in pkg/cart",
    "engine": { "name": "opencode", "version": "1.2.3", "model": "..." }
  },

  "environment": {
    "image": "ghcr.io/acme/dev:1.4.2",
    "image_digest": "sha256:9f2c...",       // replay pulls by digest, never by tag
    "platform": "linux/arm64",
    "lockfiles": {
      "go.sum": "sha256:aa11...",
      "package-lock.json": "sha256:bb22..."
    },
    "env_whitelist": ["PATH", "HOME", "CI"] // names only, never values
  },

  "commands": [
    {
      "index": 0,
      "argv": ["go", "test", "./pkg/cart/..."],
      "cwd": "/work",
      "started_at": "2026-12-12T10:05:02Z",
      "duration_ms": 12400,
      "exit_code": 0,
      "stdout": {
        "raw_sha256": "sha256:cc33...",       // byte-exact
        "normalized_sha256": "sha256:dd44...",// timestamps/paths/ports/uuids stripped
        "bytes": 8421
      },
      "stderr": { "raw_sha256": "sha256:ee55...", "normalized_sha256": "sha256:ff66..." },
      "artifacts": ["test-output.txt"]
    }
  ],

  "filesystem": {
    "diff_sha256": "sha256:7788...",        // git diff of /work at session end
    "untracked": ["pkg/cart/cart_test.go"], // agent-created files, by path only
    "outside_work_writes": []               // writes outside /work; any entry => review
  },

  "egress": [
    { "host": "proxy.golang.org", "port": 443, "allowed": true,  "bytes": 18422 },
    { "host": "evil.example",     "port": 443, "allowed": false, "reason": "not in allowlist" }
  ],

  "secrets": {
    "brokered": ["github.com"],             // hosts the proxy injects auth for
    "env_secret_vars_absent": true,         // assertion, recorded by the supervisor
    "assertion": "no env var in the sandbox matched the secret registry"
  },

  "signing": {
    "key_id": "sha256:...",                 // omitted in v0 dev builds; required for release
    "signature": "base64:..."
  }
}
```

## Verification algorithm

```
verify(bundle):
  1. recompute bundle_id over canonical JSON  -> mismatch => UNVERIFIABLE
  2. verify signature if present               -> mismatch => UNVERIFIABLE
  3. resolve image by image_digest             -> missing   => UNVERIFIABLE
  4. fetch repo, checkout commit                -> missing   => UNVERIFIABLE
  5. refuse if subject.dirty == true            -> UNVERIFIABLE
  6. start fresh sandbox, apply env_whitelist (names only)
  7. for each command in order:
        run argv in cwd, capture as recorded
        if exit_code differs                     -> DIVERGE
        if normalized_sha256 differs             -> DIVERGE
        if raw differs but normalized equal      -> NONDETERMINISTIC
  8. compare filesystem.diff_sha256             -> differs => DIVERGE
  9. result = worst outcome across steps
```

Worst-outcome ordering: `DIVERGE` > `UNVERIFIABLE` > `NONDETERMINISTIC` > `MATCH`.

## Divergence classes

| Class | Meaning | Exit code |
|---|---|---|
| `MATCH` | Reproduced exactly | 0 |
| `NONDETERMINISTIC` | Same exit code; output differs only in normalized-noise | 3 |
| `DIVERGE` | Different exit code, or meaningful output difference | 1 |
| `UNVERIFIABLE` | Missing commit, image, signature or artifact | 2 |

`--strict` promotes `NONDETERMINISTIC` to a failure, which is what CI should use.

## Normalization rules (v0)

Applied before hashing, using documented regexes, recorded in the bundle as `normalization_version`:

- ISO-8601 timestamps → `<ts>`
- Durations and elapsed times → `<dur>`
- Absolute paths containing the sandbox root → `<work>`
- Random ports → `<port>`
- UUIDs and request IDs → `<id>`
- Temp file suffixes (`/tmp/x7f2`) → `<tmp>`

Anything not on this list is *meaningful* by default. If a project needs more normalization, it must be added explicitly and versioned — silent normalization would hide real divergences.

## Threat model notes

**In scope for v0:** an agent that reports results it did not achieve, omits commands, or edits tests. The recorder is the parent of every command and is not writable by the agent.

**Out of scope for v0:** kernel-level escape from the container; an agent running as root with the docker socket; a compromised control plane. Documented in `SECURITY.md` when it lands.

## Versioning

`evidence/v0` → `v1` requires a written migration note. Adding fields is a minor bump (readers ignore unknown fields); changing hash inputs or normalization is a major bump, because old bundles must remain verifiable with the rules they were created under.
