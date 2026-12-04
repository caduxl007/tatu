# Safety Contract

This document is the contract that all code in this repo must respect.
It distills lessons from documented incidents in earlier cleaners.
Changes here require a PR.

## The 13 rules

1. **Preview before everything.** No real cleanup runs unless the user has
   a way to see exactly what will be affected. The CLI requires `--yes` or
   typed confirmation for real mode. No exceptions.

2. **Fail-closed.** If the library cannot prove a path is safe, it
   refuses — it never "tries anyway". A refusal names the cause and the
   next action (`refused: <reason>` in the plan).

3. **Single deletion funnel.** Every deletion goes through the `core`
   package (validation + oplog). New code must not call `os.Remove*`
   directly on a user path — review rejects it. The funnel decides on its
   own: each deletion function in `core` refuses what is never its target,
   even if the caller (CLI, app, library) asks for it (ADR-014/016).

4. **Allowlist, not blocklist.** Cleaning happens only inside known roots
   (`core.AllowedCleanRoots`). Blocklists always leave a hole; allowlists
   leave an item out, which is the safe error.

5. **SIP/TCC are untouchable.** `/System`, `/Library/Apple`, `/private/var/db/powerlog`,
   `/Library/Updates`, `/macOS Install Data` are never a target — not with
   sudo, not with the user's permission.

6. **Never live SQLite databases.** Telemetry `Current*` DBs have
   WAL/SHM files that a writer may be using; mtime/size do not prove
   inactivity. Only `Archived*`/rotated files are eligible.

7. **Rebuildable cache = permanent; everything else = Trash.** Permanent
   deletion only for artifacts the system/app rebuilds. Any doubt → Trash.

8. **A partial scan never deletes.** A result with `scan_status: partial`
   does not feed automatic deletion; the UI shows what was missing.

9. **Complete audit.** Every action (including refusals and dry-runs)
   produces a line in `~/Library/Logs/tatu/operations.log`. A log failure
   warns, it does not stay silent (`OpLog.Err`, exit code ≠ 0). The log
   itself is untouchable: no target or funnel deletes its directory
   (ADR-027).

10. **Sudo is an event, not a state.** Each privileged operation is
    requested, justified and logged individually. Yesterday's consent does
    not count today (consent does not persist between commands).

11. **The user's whitelist is sacred and fail-closed.** `~/.config/tatu/whitelist`
    protects paths chosen by the user; an overlap with a target protects
    the entire target. If the file exists but cannot be read or is
    malformed, cleaning **stops** — loading lives inside `clean.Plan`, so
    no consumer (CLI, app) bypasses it: it never runs "without the
    whitelist".

12. **External data never becomes a path without component validation.**
    A bundle ID, an app name, a name coming from Info.plist or from any
    file a third party controls only enters a path as ONE component
    (non-empty, no `/`, no `.`/`..`). And the action boundary revalidates
    the final path — the plan may have been assembled by hand (ADR-015).

13. **Protection does not compare paths by exact string.** APFS is
    case-insensitive: every check that protects ("is inside
    ~/Library", "overlaps the whitelist") uses `core.PathWithin`
    (case-insensitive + file identity). Only the allowlist that PERMITS
    compares exactly, because there a mistake means a refusal (ADR-021).

## Defense layers

| Layer | Mechanism | Where |
|---|---|---|
| 1. Data | Pre-approved targets, data-only | `clean.DefaultTargets()` |
| 2. Validation | Root allowlist + resolved symlinks | `core.ValidateCleanPath` |
| 3. Execution | Single funnel with Trash/oplog/dry-run | `clean.Execute` → `core` |
| 4. UX | `--dry-run` as the mental default, `--yes` mandatory | `cmd/tatu` |
| 5. Tests | Pathguard + refusal locked down by tests | `core/*_test.go` |

## Reporting a vulnerability

See SECURITY.md. Improper deletion of data = maximum severity.
