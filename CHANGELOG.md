# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) ·
Versioning: [SemVer](https://semver.org/). Dates: ISO 8601.

## [Unreleased]

### Changed
- Everything is now in English: docs, ADRs, code comments, CLI messages,
  installer output and menu bar app text (ADR-029). Scripts that match
  Portuguese CLI output must be updated. JSON keys, flags and oplog fields
  are unchanged.
- **Breaking:** the typed confirmation on a TTY is now `YES` instead of `SIM`
  (exact match of the whole line; anything else, including `SIM`, aborts
  without deleting). `--yes` is unchanged (ADR-029).
- Menu bar app: numbers and dates are formatted with `en_US` instead of
  `pt_BR` (for example "14.6 GB", "Nov 19").

### Documentation
- README: new "Status and limitations" section (unsigned binaries, app built
  from source, known gaps); fixed the stale `app/CleanBar/` path.
- New `docs/RELEASING.md` with the release and first-public-release checklist.

### Security
- `purge`: key detection inside an artifact was case-sensitive
  (`ID_RSA`, `.PEM` got through) and ignored `.p12`, `.jks`, `.keystore`,
  `.ppk`, `.p8`, `.mobileprovision` and variants such as `id_ed25519_sk`.
- Menu bar app: it picked the "newest" `tatu` binary among three
  folders — a binary planted with a forged date in `/opt/homebrew/bin`
  (writable by the admin group) would win and run with `--yes`. The order
  is now fixed and only a binary whose file and folder only you (or root)
  can modify is accepted; `TATU_BIN` only in debug builds (ADR-028).
- CLI: app names (the `.app` file name), bundle IDs and paths were
  printed raw — a name containing `ESC[2J`/CR repainted the listing and the
  confirmation prompt. Control characters become `?` (`ui.Safe`), and colors
  are only emitted on a terminal (pipes/files get plain text).
- Clean funnel and symlinks: the funnel validated the path with `~` expanded
  and deleted the raw string (relative to the cwd); an allowed root that was
  a symlink (`~/Library/Logs -> ~`) widened the allowlist to the entire
  home; and a target whose folder is a symlink had preview ≠ action. All
  three are refused.
- `uninstall`: running-app detection failed open — a process running
  from inside the bundle under another name (helper, login item), an app
  without `CFBundleExecutable`, or `ps` being unavailable counted as
  "closed". Now any process from inside the bundle counts, and an
  unavailable list refuses. On a real machine: Claude and OpenBot, while
  open, are now detected. `--bundle` also gained the sibling guard of the
  batch mode.
- `clean`: the `user-logs` target (`~/Library/Logs`) deleted
  `~/Library/Logs/tatu` — the operations.log. Every real cleanup wiped the
  audit history, and subsequent writes failed silently. The log
  directory is now untouchable (ADR-027).
- Truthful oplog (rule 9): a write failure ends the command with an error
  instead of being swallowed; a child refused in the middle of a target does
  not hide what was already deleted; a purge deletion interrupted midway is
  recorded as `partial`, never as "kept". Log is 0600.
- A partial scan never decides deletion (rule 8): an unreadable subfolder
  made purge judge age/size from only the readable part (eligible, then
  half-deleted), and so did `clean --older-than`. The scan now marks
  `partial` and the item stays.
- `purge`: a folder with a generic name (`build`, `dist`, `target`, `vendor`)
  with no project file next to it (e.g. the Go package `internal/build`) was
  eligible, and a new file neither committed nor ignored inside the artifact
  was not protected. Now both stay; in a repo, only what the project
  ignores is eligible (ADR-026).
- `purge`: the permitted area was a list of prohibitions — `/Applications`
  (node_modules of Electron apps), `/opt/homebrew`, `/Users/Shared` and
  the whole of `~/Documents` were valid roots. Now only the home (minus the
  whole standard folders) and subfolders of external volumes, and never
  inside a `.app` (ADR-025).
- Whitelist: execution did not re-read it (an entry added between the preview
  and the YES, or a `PlanItem` assembled by an embedder, protected nothing)
  and a broken symlink in place of the file counted as "no whitelist". Now
  execution re-reads it and, if unreadable, deletes nothing; a broken
  symlink fails closed.
- `HOME` missing, relative, `/` or nonexistent: the allowlist became the
  system's `/Library/*` and the whitelist a relative path (silently empty).
  Now the plan fails and every validation refuses
  (`core.SafeHome`, `ErrUnsafeHome`).
- CLI: the interactive confirmation came BEFORE the list — `clean` said "will
  DELETE the items above" with nothing above, and `purge`/`--leftovers` only
  listed after the YES. Now clean, purge, uninstall (with each leftover of
  `--with-data`) and `--leftovers` show what will be affected and only then
  ask for confirmation (rule 1).
- `purge --older-than` accepted `0s` and negative values (`-24h`), which
  turned off the age protection and made even a project in use eligible.
  Negative durations are refused in all commands and purge requires a
  minimum of 1 day.
- Distribution: CI's `checksums.txt` had the `dist/` prefix and the
  installer never found the entry — installing via `curl | bash` always
  failed. The release now comes from `scripts/release.sh`, with an
  end-to-end installer test in CI; actions pinned by SHA; `gh release create`
  in place of a third-party action; provenance attestation; Go 1.26 (closes
  2 stdlib CVEs, one in the XML parser used for `Info.plist`) with
  `govulncheck`. Installer is HTTPS only, validates the version and is
  immune to an interrupted download (ADR-024).
- `uninstall --leftovers`: data of INSTALLED apps was flagged as
  orphaned (Setapp apps, iOS apps on the Mac, a bundle ID with different
  case, shared vendor data, preferences that do not belong to an app).
  The inventory now includes subfolders, iOS apps and Spotlight; IDs are
  case-insensitive; Preferences are out of the search (ADR-023). On a real
  machine: 45 → 12.
- Menu bar app: a preview restored from disk authorized an action if the app
  was reopened in under 5 min, and the saved Projects preview did not
  keep the age — 90 days on screen, `purge --yes --older-than 7d` on the
  action. Now only a preview measured in this run, with the current arguments,
  enables the button; superseded results are discarded (ADR-022).
- `uninstall`: the `Info.plist` reader ignored nesting — a
  `CFBundleIdentifier` inside `NSExtension` won over the top-level one and
  `--with-data` targeted the data of ANOTHER app. Only the root dict counts now.
- `purge` and whitelist: APFS is case-insensitive, but the guards
  compared strings — `~/library/...` got past the `~/Library` block
  (deleting app data forever), the home in a different case
  became a purge root, and the entry `~/Library/Caches/yarn` did not protect
  `Yarn`. Protections now compare case-insensitively and by file identity
  (ADR-021, rule 13).
- Distribution: the Go module, `install.sh`, README and the app's install
  command pointed to `github.com/cadu/tatu` — ANOTHER person's account.
  Everything now uses `github.com/caduxl007/tatu`, with a test that locks
  the consistency (ADR-020). **Breaking** for anyone importing the library.
- CLI: a stray argument caused the following flags to be IGNORED — in
  `tatu purge --yes ~/code --dry-run` the `--dry-run` vanished and purge ran
  for real. An unexpected argument is now refused in clean, purge,
  uninstall, history, status and whitelist (which pretended to accept `add`).
- `purge`: the tracked-files check (ADR-017) ran `git` with the
  configuration of the scanned repo — a malicious `core.fsmonitor` in a
  downloaded project executed code on any `tatu purge` (including
  `--dry-run` and the app's automatic preview). Git now runs with fsmonitor
  and hooks disabled and without inherited `GIT_*` (ADR-019).
- `uninstall`: a hostile bundle ID or app name (`../../Documents`, `..`,
  empty) became a leftover path — `--with-data` could send the entire
  `~/Documents` or `~/Library` to the Trash. Now those apps
  are refused with a cause, and `Execute` revalidates the bundle and each
  leftover against the exact evidence before moving anything (ADR-015).
- `uninstall`: `Execute` re-checks at the action boundary whether the app
  started running after the plan (picker/YES prompt) and whether the plan's
  bundle ID and name match the bundle on disk. `uninstall --leftovers`
  revalidates each orphan with the same predicate as the search: a forged
  path, `com.apple.*`, a helper or an app reinstalled since the preview
  stay (also in dry-run).
- CLI: the confirmation read only the first word (`fmt.Scanln`), so
  "YES trash" confirmed. Now the 5 destructive commands use a single
  gate that requires the line to be exactly `YES`.
- `purge`: `core.PurgeRemove` deleted any directory outside the SIP
  prefixes — including the home itself. Now it only accepts a real directory
  named like an artifact (`node_modules`, `target`…), outside `~/Library` and
  that is neither the home nor an ancestor of it. `purge.Execute` only deletes
  inside the active roots and logs each refusal in the oplog (ADR-016).
- `purge`: an artifact with a tracked file in the project's repo (a
  GitHub Action's committed `dist/`, a committed `vendor/`) was deleted
  permanently — `.git` only protected a nested repo. Now it is
  protected; git being unavailable or erroring also protects (ADR-017).
- `purge`: `~/.config/tatu/purge_roots` with `~`, `/`, an ancestor of the
  home, `~/Library…` or a relative path aborts the purge (`ErrUnsafeRoot`)
  instead of sweeping `~/Library`/`~/Documents` looking for `build`/`dist`.

### Added
- Redesigned menu bar app: Home → Caches · Projects ·
  Removed apps · History navigation; `purge` and `uninstall --leftovers` in
  the app, each with a preview, a written consequence and a two-step inline
  confirmation (only with a preview under 5 min old — ADR-018); operation
  history inside the app (previews hidden by default); "shell" disk
  gauge; Liquid Glass on macOS 26 with a material fallback;
  light/dark, Reduce Motion, VoiceOver and shortcuts (⌘R, ⌘[, Esc).
- `purge.ExecuteRoots` (lib): executes against the same roots injected
  into `DiscoverRoots`; `core.ValidatePurgeRoot`, `core.PurgeArtifactNames`.

### Changed
- Menu bar app: opens instantly (cached previews, including across
  runs) and only re-measures what is older than 10 min, in parallel; no
  persistent process (`status --watch` is gone: RAM is not something tatu
  cleans). Requires macOS 14+.
- `uninstall --leftovers` ~9x faster (10.9s → 1.2s on a real
  machine): the installed-apps inventory only reads Info.plist, without
  measuring bundles or listing processes.

### Fixed
- Menu bar app: ⌘R during the section's action measured the middle of the
  operation and marked the preview as fresh; the button did not become
  "Refresh preview" when the 5 min expired without interaction; identical
  days from different years collided in the history. History is now decoded
  off the main thread and grouped only when the data changes.
- Menu bar app: the CLI timeout only sent SIGTERM and then waited for the
  output without a limit — a process ignoring TERM or a grandchild holding
  the output hung the app on "Cleaning…". It now escalates to SIGKILL and the
  wait has a deadline.
- `scan`: the `Tree` deadline did not apply inside walks already started (a
  hung network mount held the scan forever, against ADR-005).
- `clean`: the subfolder claim only applied to direct children — a
  target at `Caches/Google/Chrome` would be deleted along with `Google/` by
  the broad target (latent: no default target is nested like that).
- `status --watch`: with collection slower than the interval, it could emit
  one more snapshot after being cancelled (intermittent CI test).
- Menu bar app: it looked for `/usr/local/bin/tatu` first, but the installers
  write to `~/.local/bin` — an old binary forgotten in `/usr/local/bin`
  won forever. It now uses the most recently installed one (`TATU_BIN`
  still takes priority).
- `clean`: a target with `Trash: true` moved the whole root to the Trash —
  taking subtrees of more specific targets (with their own rules) and
  ignoring `--older-than` per child (the preview promised X, the action freed
  0 or everything). It now sends the eligible children to the Trash one by
  one, through the funnel (`core.TrashCleanPathIn`), and preserves the
  directory — same as permanent mode. No default target uses `Trash` today.
- `clean`: the oplog recorded targets as `/Library/Caches/…` (without the
  home) — `tatu history` showed wrong paths from the start. With
  `Options.HomeDir`, the plan validated against the process's `$HOME` and
  execution against the injected home (preview ≠ action); now plan, execution
  and oplog use the same home.
- Trash: items with the same name moved in the same millisecond (leftovers
  `Caches/<id>`, `WebKit/<id>`, `Containers/<id>`…) collided on the
  timestamped name — `uninstall --with-data` stopped midway with "file exists"
  and files OVERWROTE the previous item already in the Trash. Now the name is
  reserved atomically and never overwrites.
- Interactive picker: q/Esc/Ctrl-C/Ctrl-D now truly ABORT — before, they
  confirmed the marked selection (risk of unintended uninstallation).
- `--older-than 30d`/`2w` failed to parse (flag.Duration does not accept `d`):
  custom flag with days/weeks, with no multiplication overflow.
- Menu bar app: JSON decoder with convertFromSnakeCase (dry_run etc.
  never decoded) and reading the pipe before wait (deadlock >64KB).
- Funnel closed for library use: `clean.Execute` revalidates each item
  against the allowlist at the action boundary; child deletion moved to
  `core.RemoveCleanPathIn`; `core.PurgeRemove` refuses an empty/root/protected
  path.
- `Options.HomeDir` propagated end to end (whitelist, pathguard,
  Trash, oplog) — before, it only expanded the targets.
- The clean confirmation now happens AFTER the plan (the user sees the
  totals; whitelist validated before the gate).
- `purge --json`: `dry_run` is a bool again (it was a string).
- Memory: page size read from the vm_stat header (Intel 4KB is no longer
  multiplied by 4x); collectors use CommandContext.
- PlanMultiOfApps: duplicate copies prefer the one that is not running;
  a missing bundle becomes a visible refused plan (not a silent skip).
- Purge protections: .git as a file (worktree/submodule) counts as a
  repo; keys are also checked in the immediate sublevel.
- `--older-than` in clean measures in a single walk (before: full walk +
  re-filter = doubled I/O); FindOrphans uses the parallel inventory.

### Added
- Official pixel art mascot (`assets/mascot.svg` vector `crispEdges` with no
  blur + `assets/mascot.png` 640×640 transparent) applied in `README.md`, and
  a mini version in ANSI TrueColor half-blocks for the terminal (`ui.Mascot`,
  `ui.Banner`, `tatu version` and `tatu help`). TTY-only and honors `NO_COLOR`:
  pipes and scripts keep receiving plain text.
- Public library: `internal/*` packages moved to an importable layout
  (`github.com/caduxl007/tatu/{core,clean,scan,status,uninstall,purge,ui}`),
  with an embedder API — `context.Context` in long operations (honest partial
  result on cancel), environment-free injection (`Options.HomeDir`,
  `Options.WhitelistPath`, `purge.DiscoverRoots`,
  `uninstall.ListAppsInRoots`, `core.NewOpLogAt`) and sentinel errors
  (`clean.ErrWhitelistUnreadable`, `purge.ErrRootsUnreadable`,
  `uninstall.ErrAppNotFound`). Safety invariants remain inside the library
  (ADR-014). doc.go per package + runnable examples.
- Interactive `tatu uninstall`: multi-select picker with search (arrows/j/k,
  space selects, `a` all, `/` search, enter reviews) and batch execution.
  Without a TTY it refuses with a cause and next action.
- Sibling guard: with `--with-data`, apps with another installed copy
  keep their personal data (note in the result).
- `tatu uninstall --leftovers`: cleans leftovers of already-uninstalled apps.
  False-positive guards: `com.apple.*` never, helpers/updaters
  excluded, installed-prefix guard (an installed bundle's prefix protects the
  candidate), exact matching, ≥3 labels. Everything goes to the Trash.

### Changed
- Project renamed from clean-my-mac to **tatu** (ADR-012): binary
  `cmm` → `tatu`, module `github.com/caduxl007/tatu`, config in
  `~/.config/tatu/` (whitelist, purge_roots), oplog in
  `~/Library/Logs/tatu/operations.log`, app key `TatuBinaryPath`.
  No migration from the old paths: there were no users.

### Added
- Terminal UX: animated spinner with running totals during
  measurement ("Measuring Yarn cache… 12.3GB · 45k files"), output grouped
  into sections (➤ Developer tools / Browsers / User essentials / Logs) with
  ✓/◎/✗ and idles. TTY-aware: pipe/JSON stays clean; spinner on stderr.
- Age rules: `tatu clean --older-than 30d` cleans only what has been idle
  for more than 30 days (age = most recent activity inside the subtree).
  Preview and deletion share the predicate; age re-checked at the deletion
  boundary.
- `tatu purge`: finds rebuildable artifacts (node_modules, target,
  dist, .next…) with `--older-than` (default 7d). Protections: nested
  `.git`, deploy keys, unverifiable age = never eligible.
  Deletion via `core.PurgeRemove` (funnel + oplog). Roots configurable in
  `~/.config/tatu/purge_roots`; `tatu purge --roots` shows the config.
- `scan.Entry.ModTime`: most recent activity seen in the subtree.
- `tatu status --watch [--interval 2s]`: continuous NDJSON stream (one JSON
  line per snapshot) for the menu bar app. Cached hostname (warm
  collector), interval clamped to a 250ms minimum, Ctrl-C ends cleanly.
  A collector that fails becomes `collect_errors` in the snapshot — the stream continues.
- `tatu uninstall`: uninstallation with leftover detection by exact evidence.
  - `--list` enumerates installed apps (bundle ID, size, running).
  - `--bundle <id> [--dry-run] [--with-data] [--yes]`: the bundle goes to the
    Trash; personal data (prefs, Application Support) kept by default.
  - Exact matching by bundle ID or exact app name — never vendor-prefix
    or wildcard; neighbors with a common prefix (`.beta`, `.helper`) do NOT match.
  - A running app is refused (pgrep -x, literal match); an app without
    Info.plist is not uninstallable; Group Containers out of scope.
  - Info.plist read via `plutil -convert xml1` + sequential XML decoder
    (never parse `plutil -p`, which is not a stable API across macOS versions).
- Per-app targets prioritized by real usage (ADR-009): Yarn, pnpm store,
  Playwright browsers, Chrome cache, Arc cache, Xcode DerivedData.
- Claim semantics between targets: a specific target "owns" its subtree; the
  broad target (`~/Library/Caches`) neither measures nor cleans what has an
  owner — eliminates double counting in the total and double deletion on execution.
- New allowlist roots: `~/Library/pnpm`, `~/Library/Developer/Xcode`.
- Tests: all default targets pass the pathguard (invariant per
  new target); claim without double counting; broad target preserves
  foreign subtree on execution.
- Refusal by design documented: `~/.ollama/models` (models are user
  data, not a rebuildable cache) — outside the allowlist on purpose.
- User whitelist (`~/.config/tatu/whitelist`, one path per line,
  `#` comment): conflicting targets are kept and logged as
  `kept/whitelist`. Fail-closed inside the library: an unreadable file or one
  with an invalid line makes `Plan` fail — cleanup aborts, never proceeds without it.
  The `tatu whitelist` command shows the state and how to edit.
- Whitelist tests: exact target protection, a nested entry protects
  the whole target, a root protects nested, unreadable/invalid fail closed,
  absent = empty, comments ignored.
- Integration tests of the deletion funnel (`internal/clean/clean_test.go`)
  with a hermetic `$HOME`: dry-run does not delete and records the preview; real cleanup
  removes content while preserving the directory; a Trash target goes to the Trash;
  a target outside the allowlist is refused and NOTHING runs; a nonexistent target is a
  no-op measuring zero.

### Fixed
- `core.homeDir` now honors `$HOME` (before, `user.Current`, which ignores
  environment override — it prevented hermetic tests).
- `core.MoveToTrash` did not expand `~` (it would fail in production with literal paths).
- Symlink resolution covers nonexistent paths (nearest existing ancestor):
  without it, targets not yet created under `/var` fell outside the
  `/private/var` prefix on macOS and were wrongly refused.


## [0.1.0] - 2026-11-13

### Added
- `internal/core` library: fail-closed pathguard (root allowlist),
  routing to the Trash and JSONL operations.log.
- Concurrent scanner with a deadline and `scan_status` complete/partial/unavailable.
- `clean` module with safe user-level targets and a reviewable plan.
- Read-only `status` (disk via Statfs, memory via vm_stat).
- `cmm` CLI: `clean`, `scan`, `status`, `history`, `version` — all with
  stable `--json` output for consumption by the app.
- Confirmation gate: real cleanup requires `--yes` or typing YES.
- Menu bar app (SwiftUI MenuBarExtra) consuming the CLI via JSON.
- Tests: pathguard (allow/block/escape) and vm_stat parser.
- Safety contract (docs/SAFETY.md) and ADRs (docs/DECISIONS.md).

[Unreleased]: https://github.com/caduxl007/tatu/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/caduxl007/tatu/releases/tag/v0.1.0
