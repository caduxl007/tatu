<img align="right" src="assets/mascot.svg" width="168" alt="Pixel art mascot of the tatu (armadillo)">

# tatu

Safe macOS cleanup Go library + CLI (`tatu`) + menu bar app.
100% original implementation, no third-party code, **zero dependencies**
(pure stdlib — ADR-006).

## Installation (CLI)

```sh
curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash
```

**Fail-closed** checksum verification (a mismatch aborts, nothing is
installed), HTTPS only, zero sudo (`~/.local/bin`). Version pin:
`TATU_VERSION=v0.2.0`; prefix: `TATU_PREFIX=…`. Or straight from the release:
download the binary from
[releases](https://github.com/caduxl007/tatu/releases) and check the SHA-256.

The checksum proves integrity, not authorship (the binary and the checksum
come from the same release). To prove that the binary was built by this
repository's CI from the tag, verify the provenance attestation:

```sh
gh attestation verify tatu-vX.Y.Z-darwin-arm64 --repo caduxl007/tatu
```

## Status and limitations

tatu deletes files, so read this before trusting it with your Mac:

- **Binaries are not signed or notarized.** Releases carry a SHA-256 checksum
  and a build provenance attestation (see above), but no Apple Developer ID
  signature. The installer downloads with `curl`, which does not set the
  quarantine flag, so Gatekeeper stays out of the way; a binary downloaded
  through a browser may be blocked until you allow it explicitly. Signing and
  notarization are tracked in `docs/DECISIONS.md` (Pending).
- **The menu bar app is built from source** (`app/build-app.sh`, see
  [app/README.md](app/README.md)). It is not distributed as a signed bundle and
  never deletes anything itself: it shells out to the installed `tatu` binary.
- **Always preview first.** `tatu clean --dry-run` shows exactly what would
  happen. Real runs require `--yes` or a typed confirmation.
- Age checks use `mtime` only, the audit log has no rotation yet, and orphan
  detection can still list some CLI-tool caches. These are known and listed
  under *Pending* in `docs/DECISIONS.md`.
- macOS only. Releases ship `arm64` and `amd64` binaries; CI runs the tests on
  `macos-latest` (Apple Silicon) and cross-compiles the Intel binary without
  running it.

Found a vulnerability? Do not open a public issue; see
[SECURITY.md](SECURITY.md).

## Using as a library

```sh
go get github.com/caduxl007/tatu
```

```go
import (
    "context"

    "github.com/caduxl007/tatu/clean"
    "github.com/caduxl007/tatu/core"
)

// Preview ALWAYS first — it is the library contract
plan, err := clean.Plan(clean.DefaultTargets())
if err != nil {
    return err // unreadable whitelist = fail-closed
}
for _, it := range plan {
    // it.Size, it.Whitelisted, it.Error, it.ModTime
}

log, _ := core.NewOpLog() // ~/Library/Logs/tatu/operations.log
total, freed := clean.Execute(plan, true /*dry-run*/, log)
```

Embedding without depending on `$HOME` (app, service, tests):

```go
opts := clean.Options{
    HomeDir:       "/Users/foo",
    WhitelistPath: "/etc/myapp/whitelist",
    OlderThan:     30 * 24 * time.Hour, // only idle for 30d+
}
plan, _ := clean.PlanWithOpts(ctx, clean.DefaultTargets(), opts)
```

Surfaces: `clean` (caches), `purge` (project artifacts), `uninstall`
(apps + leftovers with exact evidence), `status` (read-only metrics +
NDJSON watch), `scan` (measurement with a deadline), `core` (deletion
funnel — pathguard, Trash, oplog). The safety invariants live inside the
library: **no consumer bypasses the pathguard or the fail-closed
whitelist** (ADR-014).

## Layout

```
assets/              Official pixel art mascot (SVG crispEdges + transparent PNG)
cmd/tatu/            CLI: clean, scan, status, history (with stable --json)
core/                Safety: pathguard, trash, operations.log
scan/                Concurrent scanner with a deadline and partial/complete status
clean/               Cleanup targets + reviewable plan (dry-run)
purge/               Rebuildable project artifacts, with safeguards
uninstall/           App uninstall + leftovers with exact evidence
status/              Read-only metrics (disk, memory)
ui/                  TTY-aware terminal (spinner, picker, ANSI mascot)
app/TatuBar/         SwiftUI menu bar app (consumes the CLI via JSON)
```

## Safety principles

- Every deletion goes through the `core` package: path validation + log.
- Fail-closed: a path outside the allowed roots is refused, not "best effort".
- `--dry-run` before anything destructive.
- `~/Library/Caches` etc. are deleted permanently (rebuildable); targets with `Trash: true` go to the Trash.
- Scans have a deadline; a partial result never becomes a silent deletion.
- Protected paths are never touched: `/System`, `/Library/Apple`, `/private/var/db/powerlog`, `/Library/Updates`.

## Usage

```sh
make build
./bin/tatu clean --dry-run             # ALWAYS preview first (animated on a TTY)
./bin/tatu clean --older-than 30d      # only what has been idle for more than 30 days
./bin/tatu purge --dry-run             # project artifacts (node_modules…)
./bin/tatu purge --older-than 7d       # default 7d; --roots configures roots
./bin/tatu uninstall --list            # apps + leftovers by bundle ID
./bin/tatu status --json               # for the app/UI
./bin/tatu whitelist                   # user-protected paths
./bin/tatu history                     # audit
```

## Roadmap

- [x] Per-app targets (Yarn, pnpm, Playwright, Chrome, Arc, Xcode DerivedData)
- [x] `uninstall` with leftover detection via bundle ID
- [x] Whitelist (`~/.config/tatu/whitelist`) with fail-closed
- [x] Watch mode (`status --watch` NDJSON) for the menu bar
- [ ] Privileged helper (SMAppService) for system caches
- [ ] Cleanup with exclusions (whitelist inside the target)
