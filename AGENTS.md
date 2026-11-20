# AGENTS.md

Shared source of truth for any AI agent (or human) working in this repo.
Read it fully before the first change. It is a contract, not a suggestion.

## Project

tatu is a macOS cleanup lib + CLI (`tatu`) + menu bar app.
It deletes files on users' machines, so **safety rules outrank speed,
features, and convenience — always**. When in doubt, refuse or skip;
never "try anyway".

Read before touching anything deletion-related:

- `docs/SAFETY.md` — the 13 safety rules (allowlist-only roots, fail-closed,
  single deletion funnel, preview-before-delete, whitelist is sacred)
- `docs/DECISIONS.md` — ADRs. Never edit an ADR; supersede it with a new one.
- `SECURITY.md` — threat model

## Non-negotiables

1. Every deletion goes through `core` (pathguard + trash + oplog).
   No direct `os.RemoveAll`/`os.Remove` on user paths outside the funnel.
   `core.PurgeRemove` is the funnel for project artifacts (outside
   AllowedCleanRoots by design — see ADR-011 for its own guards).
2. `core.ValidateCleanPath` is allowlist-based. Adding a new allowed root
   requires an ADR explaining why nothing sensitive lives under it.
3. New cleanup targets must be rebuildable (or Trash-routed), must pass
   `ValidateCleanPath`, and must ship with a refusal test. User-authored
   data (e.g. `~/.ollama/models`) is never a target — see ADR-009.
4. Leftover matching in `uninstall` is exact bundle ID / exact app name.
   Never vendor prefixes, never wildcards (ADR-010).
5. Real (non-dry-run) destructive commands require `--yes` or typed
   confirmation. No exception for convenience or scripting.
6. Whitelist loading lives inside `clean.Plan` on purpose: CLI, app, any
   consumer — nobody bypasses fail-closed (ADR-008).
7. Never parse `plutil -p` output; use `plutil -convert xml1` + XML decoder.
8. Never run privileged operations in tests or CI. CI smoke tests are
   dry-run only.

## Commands

```sh
make build            # builds bin/tatu
make vet              # go vet
make test             # go test ./...
go test -race ./...   # run this before declaring work done
gofmt -w .            # formatting; gofmt -l . must print nothing
make install          # installs to ~/.local/bin/tatu (PREFIX=… to change)
```

Verification standard: `gofmt -l .` empty, `go vet ./...` clean,
`go test -race ./...` green. If your change touches a deletion path, also
read the specific test files for that package and add coverage there.

## Tests are hermetic

Tests never touch the real `$HOME`, `/Applications`, or user caches.
Pattern: `t.Setenv("HOME", t.TempDir())` + fake dirs/bundles. If a test
needs to scan app roots, override the package-level roots var (see
`uninstall.AppsRoots` in tests). A test that deletes something real is a
bug, not a test.

## Commit standard

**Conventional Commits, messages in English.** One commit per logical
change; the subject says what changed, the body says why when non-obvious.

```
<type>(<scope>)?: <imperative summary, lowercase, no period>

[optional body: motivation, trade-offs, incident context]
[optional footer: refs #issue, ADR-0NNN]
```

Types:

- `feat:` new user-facing capability (bumps minor)
- `fix:` bug fix (bumps patch)
- `sec:` security hardening or incident fix — highest review priority
- `refactor:` no behavior change
- `test:` test-only
- `docs:` docs/ADR/CHANGELOG only
- `chore:` tooling, CI, build
- `perf:` performance without behavior change

Scopes when useful: `core`, `clean`, `scan`, `status`, `uninstall`, `cli`,
`app`. Examples: `feat(uninstall): detect WebKit leftovers by bundle ID`,
`sec(core): resolve symlinked ancestors before allowlist comparison`.

Rules:

- Subject ≤ 72 chars, imperative mood ("add", not "added"/"adds")
- Breaking change: `!` after type or `BREAKING CHANGE:` footer
- A behavior change visible to users requires a `CHANGELOG.md` entry in
  the same commit
- A structural decision requires the ADR in the same commit
- Never mix safety-critical changes with unrelated refactors in one commit
- No AI attribution trailers

## CHANGELOG and versioning

Keep a Changelog format, SemVer tags (`vX.Y.Z`). The `[Unreleased]`
section is updated in the commit that introduces the change, not later.
Releases are tag-driven; CI builds binaries + checksums on `v*` tags.

## Documentation habit

Every phase of work updates docs in the same change:

- New rule → `docs/SAFETY.md`
- New decision/trade-off → new ADR in `docs/DECISIONS.md`
- User-visible change → `CHANGELOG.md`
- Incident or near-miss → ADR with the failure story, plus the test that
  locks it (the fix, the layer that should have caught it, and the test
  that now does)

## What this project does not do

- No background daemons, schedulers, or silent cleanup
- No sudo without a per-operation, logged request
- No broad system modification, privacy resets, or app-bundle patching
  (`mo slim`-style Intel stripping is explicitly out of scope)
- No wildcard/vendor-prefix leftover matching, ever
- No "just one more flag" for edge cases: prefer safer defaults or an
  explicit refusal with a named cause and next action
