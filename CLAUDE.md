# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

@AGENTS.md

AGENTS.md (imported above) is the binding contract: safety non-negotiables,
verification standard, commit/CHANGELOG/ADR rules. This file only adds what
you need to navigate the code; it does not restate those rules.

## Commands

```sh
make build                                   # bin/tatu, Version via git describe
go test -race ./...                          # required before declaring done
go test -race ./clean -run TestWhitelist   # single package / test pattern
go vet ./... && gofmt -l .                   # gofmt -l must print nothing
./bin/tatu clean --dry-run --json             # same smoke CI runs (dry-run only)
```

CI (`.github/workflows/ci.yml`, macos-latest; actions pinned by SHA) runs vet,
`go test -race`, `govulncheck`, build, `scripts/test-install.sh` (installer
end-to-end against a local `file://` release), Swift tests and dry-run smoke;
`v*` tags run `scripts/release.sh` (the only source of binaries + checksums),
govulncheck on the binaries, provenance attestation and `gh release create`
(ADR-024). Go: `go 1.25.0` minimum, `toolchain go1.26.11`.
No external Go dependencies (ADR-006) — keep it stdlib-only.

## Language

Everything is in English: code comments, docs (`README.md`, `docs/SAFETY.md`,
`docs/DECISIONS.md`), user-facing CLI and app messages, and commit messages
(AGENTS.md). ADRs written before the switch to English were translated
without changing their decisions.

## Architecture

Three deletion surfaces, each a plan → review → execute pipeline, all ending
in `core` and the JSONL oplog (`~/Library/Logs/tatu/operations.log`,
read back by `tatu history`):

| Surface | Package | Guard | Destination |
|---|---|---|---|
| `tatu clean` | `clean` | `core.ValidateCleanPath` (allowlist `core.AllowedCleanRoots`) + user whitelist | permanent for rebuildable caches, `core.MoveToTrash` when `Target.Trash` |
| `tatu purge` | `purge` | age cutoff, nested `.git` / SSH key-material / git-tracked-in-parent-repo checks, configurable roots validated by `core.ValidatePurgeRoot` (ADR-011, ADR-016, ADR-017) | `core.PurgeRemove` (permanent, outside the allowlist; accepts only `core.PurgeArtifactNames` outside home/`~/Library`) |
| `tatu uninstall` | `uninstall` | exact bundle ID / app name, app not running, bundle under `AppsRoots` (ADR-010) | always Trash; leftovers only with `--with-data` (`Plan.WithData`) |

Key cross-file invariants:

- **Plan and Execute share predicates.** `clean.PlanWithOpts` and
  `ExecuteWithOpts` use the same age predicate (`childEligible`); `purge.Execute`
  re-runs `inspectArtifact` at deletion time. Preview must equal action — if
  you change one side, change the other and test both.
- **Nested target claims.** `clean.nestedTargets` lets a broad target
  (`~/Library/Caches`) skip subtrees owned by narrower targets (Yarn, npm…), so
  sizes aren't double-counted and a whitelisted/refused narrow target survives
  cleaning of its parent. Adding a target under an existing one relies on this.
- **Refusals and skips are data, not errors.** `PlanItem.Error` ("refused: …"),
  `PlanItem.Whitelisted`, `uninstall.Plan.Refusal`, `purge.Artifact.Eligible`
  carry the reason; Execute logs them as `ModeSkipped` instead of acting.
- **Whitelist load is inside `clean.PlanWithOpts`** — a malformed/unreadable
  `~/.config/tatu/whitelist` fails the whole plan (ADR-008).
- `core.resolve` resolves symlinks via the nearest existing ancestor (ADR-007);
  allowlist comparisons are on resolved paths, and `core` honours `$HOME`, which
  is what makes `t.Setenv("HOME", t.TempDir())` tests hermetic.
- **The audit log is untouchable.** `core.OpLogDir` (`~/Library/Logs/tatu`)
  sits inside the cleanable `~/Library/Logs`: clean claims it and the funnel
  refuses it (ADR-027). `OpLog.Err()` must be checked after acting — commands
  fail when the history is incomplete.
- **Protective path checks use `core.PathWithin`** (case-insensitive + file
  identity, ADR-021); only the permissive allowlist compares exactly.
- `scan` does size walks (with skip lists and progress callbacks; an
  unreadable subtree sets `Entry.Partial`) and a deadline-bounded `Tree`
  returning `partial`/`complete` status (ADR-005); a partial result must
  never drive deletion.
- `status` is read-only metrics (disk, `vm_stat`, `sysctl`); `Watch`
  emits NDJSON for `status --watch`.
- `ui` is TTY-only presentation (spinner, sizes); `--json` output paths
  must stay stable because the menu bar app parses them.

`cmd/tatu/main.go` is a single-file subcommand dispatcher (`clean`, `scan`,
`status`, `history`, `whitelist`, `uninstall`, `purge`, `version`) wiring flags
to the packages above, including the `--yes` / typed-confirmation gate.

`app/TatuBar/` is a SwiftUI menu bar app (macOS 14+) built as a Swift package
(no Xcode project; `app/build-app.sh`, see `app/README.md`). `TatuStore` owns
previews/actions (an action needs a preview < 5 min old — ADR-018); all
Liquid Glass goes through `Glass.swift` (`#if compiler(>=6.2)` + material
fallback); test fixtures are real CLI JSON. It never deletes anything
itself — `TatuService.swift` shells out to the installed `tatu` binary
(`$TATU_BIN` in debug builds only; else the first *trusted* — owned by the
user or root, not group/other-writable — of `~/.local/bin`,
`/opt/homebrew/bin`, `/usr/local/bin`, fixed order — `Tatu.resolveBinary`,
ADR-028) and consumes
its JSON. Tests: `cd app/TatuBar && swift test`.

## Where to look first

- New cleanup target → `clean.DefaultTargets()`, `clean/targets_test.go`
  (`TestDefaultTargetsAllValidate`), plus a refusal test; a new root needs an ADR
  and an edit to `core.AllowedCleanRoots`.
- Safety rules → `docs/SAFETY.md`; rationale for any existing guard →
  `docs/DECISIONS.md` (ADR-001…029, plus a "## Pending (decide before publishing/evolving)" section of open decisions).
