# Architecture Decisions (ADR)

A dated record of every significant decision. A new decision gets a new
number; never edit an old one (only append "Superseded by ADR-N").

## ADR-001 — Go for the lib and CLI (2026-11-13)

**Context:** choosing the stack for lib + CLI + menu bar app.
**Decision:** lib and CLI in Go (stdlib-only as far as possible); menu bar app
in SwiftUI consuming the CLI via JSON.
**Why:** a single binary with no dependencies, trivial cross-compilation for a
future Windows/Linux, and stable JSON as the only contract with the UI (open
source lib + CLI, native app on top).
**Rejected alternatives:** Rust (faster, but FFI/Swift costs more than a
JSON pipe); pure Swift (couples the lib to the Apple ecosystem).

## ADR-002 — Allowlist of roots, never a blocklist (2026-11-13)

**Decision:** `core.ValidateCleanPath` accepts only paths inside
`AllowedCleanRoots` under `$HOME`. Everything else is refused.
**Why:** blocklists always lag behind a threat; allowlists err on the side of
doing nothing. A safe error beats freed space.

## ADR-003 — Explicit confirmation for real cleaning (2026-11-13)

**Decision:** a real `cmm clean` requires `--yes` (non-interactive) or typing
SIM (interactive). Dry-run is always free.
**Why:** the worst possible bug in this domain is deleting what the user did
not see. In the CLI, the equivalent of the review modal is the confirmation
gate. The menu bar app only sends `--yes` after an explicit click on an action
button following the preview.

## ADR-004 — Operations.log JSONL as the source of truth (2026-11-13)

**Decision:** every action records `{time, mode, action, path, bytes, reason}`
in `~/Library/Logs/clean-my-mac/operations.log`, including refusals and
dry-runs.
**Why:** post-incident auditing needs to reconstruct what happened; a failing
log warns instead of failing silently.

## ADR-005 — Scan with a deadline and explicit status (2026-11-13)

**Decision:** scans have a total budget (`--budget`, default 30s) and report
`scan_status: complete|partial|unavailable`. A partial result does not feed
automatic deletion.
**Why:** a scan stuck on a network/cloud mount is the classic cause of a
frozen UI; and a partial size read as complete leads to false estimates.

## ADR-006 — No external dependencies where possible (2026-11-13)

**Decision:** the lib uses only the stdlib (`syscall.Statfs`, `vm_stat` via exec).
**Why:** supply chain: fewer deps = fewer vectors. When a dependency becomes
necessary (e.g. gopsutil), it comes in through its own ADR with a pinned
version.

## ADR-007 — Path resolution: nearest existing ancestor (2026-11-13)

**Decision:** `resolve()` in the pathguard resolves symlinks of the nearest
existing ancestor when the final path does not exist, and re-appends the
remainder.
**Why:** on macOS `/var` is a symlink to `/private/var`; a legitimate target
not yet created under the real `$HOME` (which lives in `/var/folders/...` in
tests) kept an unresolved prefix and was refused by string comparison.
**Consequence:** path comparison always happens in resolved space, whether the
path exists or not. Found by the funnel's own tests (phase 1) — an example of
why coverage of the deletion layer comes before any feature.

## ADR-008 — User whitelist: fail-closed and total overlap (2026-11-13)

**Decision:** whitelist at `~/.config/cmm/whitelist`. (a) Loading happens
INSIDE `clean.Plan` — the CLI, the app or any consumer that tries to clean
goes through the same lock; (b) a file that exists but is unreadable or has an
invalid line = error and the cleaning is aborted (fail-closed: it never runs
"without the whitelist"); (c) any overlap between an entry and a target
(target under entry, entry under target) protects the whole target.
**Why:** (a) safety that lives only in the CLI can be bypassed; (b) proceeding
without the whitelist turns "corrupted protection" into "nonexistent
protection"; (c) there is no partial directory cleaning in v1 — between
deleting a protected subdirectory by mistake and keeping the whole target, the
asymmetric cost says keep.
**Accepted trade-off:** a user who wants to clean `~/Library/Caches/BigApp`
except `keep/` cannot do so in v1. Recorded as a pending item (cleaning with
exclusions), to be built only with selective-deletion tests.

## ADR-009 — Per-app targets, subtree claims and the Ollama case (2026-11-13)

**Context:** phase 3 (per-app targets). Real mapping of the target machine:
Yarn 14G, Ollama 4.4G, pnpm store 4.1G, Playwright 2.1G, Arc 1.5G, Chrome 636M.

**Decisions:**
1. **Subtree claims.** A specific target owns its path; the broad target
   (`~/Library/Caches`) measures and cleans EXCLUDING subtrees that have an
   owner. Without this: the total is inflated by double counting and the broad
   target would delete what the specific one just cleaned (undefined order).
2. **New allowlist roots**: `~/Library/pnpm` and `~/Library/Developer/Xcode`.
   Narrowing per target (e.g. only DerivedData) was considered; rejected
   because the allowlist validates *surface*, while the *targets* define what
   runs. Xcode Archives under the same root never become a target.
3. **Ollama models refused by design.** Models in `~/.ollama/models` are
   intentional user downloads (user-authored data), not a rebuildable cache.
   Neither a target nor an allowlist root. Filter applied: "rebuildable,
   disposable data, or backed by exact evidence?" — no.
4. **Empirical prioritization.** New targets enter by size measured on real
   machines, not by the maintainer's guess.

## ADR-010 — Uninstall: exact evidence, everything reversible, data by opt-in (2026-11-13)

**Decisions:**
1. **Exact matching.** Leftovers match by equality of bundle ID (e.g.
   `Caches/io.cadu.faketool`, `Preferences/<id>.plist`) or equality of the app
   name (Application Support, Logs). Neighbors sharing a common prefix
   (`<id>.beta`, `<id>.helper`) do NOT match. Domain anti-error rule:
   vendor-prefix/glob matching on leftovers has already deleted data of sibling
   apps.
2. **Everything goes to the Trash.** Uninstall has no permanent mode in v1 —
   maximum reversibility for the highest-risk action.
3. **Personal data by opt-in.** Prefs/Application Support stay by default;
   `--with-data` removes them (to the Trash). Preview + explicit opt-in.
4. **Running app = refusal.** `pgrep -x --` (exact literal match): the bundle
   controls `CFBundleExecutable`, and an unescaped ERE matches anything.
5. **Group Containers out of scope for v1.** They are shared among apps of the
   same TeamID; without ownership verification, do not touch.
6. **Info.plist via `plutil -convert xml1` + sequential XML decoder.**
   The output of `plutil -p` is not a stable API (booleans change between
   macOS versions, nesting is invisible).

## ADR-011 — Age rules, artifact purge and animated UX (2026-11-13)

**Context:** the user wants to configure age windows ("node_modules idle for
X days") and rich terminal feedback (see where it scans, what will go).

**Decisions:**
1. **Age = most recent activity inside the subtree** (`scan.Entry.ModTime`),
   not the directory's mtime (git/builds touch mtimes). Tests lock this in.
2. **Shared predicate.** Preview and deletion use `childEligible`; at the
   deletion boundary the age is RE-checked (whatever became active between
   preview and execution stays). Rule: probe and action with the same pattern.
3. **Purge is a surface separate from clean.** Project artifacts live outside
   AllowedCleanRoots (they are the user's work locations); protection comes
   from: default age 7d, nested `.git`, deploy keys
   (id_rsa/id_ed25519/*.pem/*.key), unverifiable age = not eligible, explicit
   `--yes`. Physical deletion lives in `core.PurgeRemove` — a central funnel
   with oplog, honoring funnel rule 1.
4. **`build`/`dist` only get in because of these protections** — they may
   contain user-authored files; without the protection checks, they would not
   be targets.
5. **Configurable roots**: `~/.config/cmm/purge_roots` replaces the defaults
   (~/Projects, ~/GitHub, ~/dev, ~/src, ~/code, ~/www); unreadable = abort.
6. **Animated UX is a layer, not the domain.** `internal/ui` (TTY-aware
   spinner, ➤ sections, colors) only emits on a TTY; pipe/JSON stays clean
   and stable. The spinner writes to stderr so stdout remains pipeable.

## ADR-012 — Rename the project to tatu (2026-11-13)

**Context:** "clean-my-mac" is descriptive, but generic and close to the
CleanMyMac brand. The tatu (armadillo) is the Brazilian animal that digs — a
short, memorable name, free on Homebrew. `tatu` was free on Homebrew and had
no relevant homonymous CLI on GitHub.

**Decision:** the project, the binary and the module are now called `tatu`
(`github.com/cadu/tatu`, `cmd/tatu`). On-disk paths:
`~/.config/tatu/whitelist`, `~/.config/tatu/purge_roots` and
`~/Library/Logs/tatu/operations.log`. This ADR replaces the names `cmm`,
`~/.config/cmm/…` and `~/Library/Logs/clean-my-mac/…` cited in ADRs
003, 004, 008 and 011; the decisions in those ADRs remain in force.

**Trade-off:** there is no fallback or refusal for the old paths because no
users existed yet. If there were, changing the whitelist path without notice
would make the protection silently disappear (rule 11) — any future rename of
a config path requires a fail-closed refusal when the old path exists.

## ADR-013 — Interactive uninstall, batch and orphan leftovers (2026-11-13)

**Context:** raise uninstall to the level of the interactive flow of competing
apps: multi-select of apps, batch execution and cleanup of leftovers from apps
already uninstalled.

**Decisions:**
1. **Interactive picker** (`tatu uninstall` without flags): multi-select with
   search (ui.Select, stdlib-only, raw mode via `stty`). Without a TTY →
   refusal with cause and next action; programmatic batch uses
   `--bundle`/`--json`. Running apps appear disabled with the reason.
2. **Sibling guard.** With `--with-data`, if another copy of the same bundle ID
   is still installed, the personal data STAYS (explicit note in the result).
   Shared data is not removed on the decision of a single app.
3. **Orphans (`uninstall --leftovers`)**: candidates = bundle-ID names
   (≥3 labels) in the known roots that are not installed. Guards against false
   positives, all closing toward NOT deleting:
   (a) `com.apple.*` never; (b) helper/updater/launcher/xpc/service… is not a
   main bundle; (c) **installed-prefix guard**: a candidate whose name has an
   installed bundle as a prefix on a label boundary
   (`com.microsoft.VSCode.ShipIt` vs installed `com.microsoft.VSCode`)
   stays — the prefix is used to REFUSE, never to delete; (d) exact name
   matching. Found in a real smoke run: the false positives above existed in
   the first version and dropped the candidates from 85 to 43.
4. Orphan removal ALWAYS goes via the Trash, with `--yes`/SIM and oplog.

## ADR-014 — Public lib layout: importable packages with internal invariants (2026-11-13)

**Context:** the project was born CLI-first with everything in `internal/`. The
long-term goal is to be an embeddable lib (menu bar app, third-party tools).

**Decisions:**
1. **Importable top-level packages** (`github.com/cadu/tatu/{core,clean,
   scan,status,uninstall,purge,ui}`); the CLI is just another consumer.
2. **A real lib API:** `context.Context` on every long operation (honest
   partial result on cancellation); environment-free injection —
   `Options.HomeDir`/`WhitelistPath` (clean), `DiscoverRoots` (purge),
   `ListAppsInRoots` (uninstall), `core.NewOpLogAt`; sentinel errors for
   handling (`ErrWhitelistUnreadable`, `ErrRootsUnreadable`, `ErrAppNotFound`,
   `ErrProtectedPath`) with `%w`.
3. **The invariants do NOT migrate to the consumer.** The fail-closed
   whitelist stays inside `clean.Plan`; the deletion funnel stays in `core`.
   The embedder gains power without gaining a bypass — this is the lib's
   differentiator, and breaking it is a breaking contract change, not a
   refactor.
4. **Docs as API:** `doc.go` per package + executable examples
   (`example_test.go`) — godoc is the public boundary; what is not documented
   there is not a contract.
5. v0.x = unstable API; first stable cut v1.0.0 with strict SemVer via module
   tags.

## ADR-015 — Incident: path traversal in uninstall leftovers (2026-11-19)

**Failure:** bundle ID (`CFBundleIdentifier` from Info.plist) and app name
(the `.app` file name) — data controlled by WHOEVER MADE THE APP — became a
file name via `filepath.Join(home, "Library/<root>", <id|name>)` without
validation. `Join` cleans `..`: a bundle ID `../../Documents` made
`tatu uninstall --with-data` send **the entire ~/Documents to the Trash**; a
bundle named `...app` (name `..`) pointed to `~/Library`; `.app` (empty name)
to the entire `Application Support`/`Caches`/`Logs`. Reproduced in a hermetic
test before the fix. Reversible (Trash), but the "exact" matching of ADR-010
was exact only for well-formed inputs.

**Layer that should have caught it:** the funnel. `uninstall.Execute` trusted
the `Plan` it received — unlike `clean.Execute` (ADR-014), it did not
revalidate anything at the action boundary, and `core.MoveToTrash` does not
validate paths (the bundle lives outside `AllowedCleanRoots`).

**Decisions:**
1. **App data never becomes a path unless it is ONE component.** Bundle ID and
   name must be non-empty, different from `.`/`..`, and contain no `/` or NUL
   (`safeComponent`). Unsafe → plan refused with cause and next action
   (remove via Finder) and no candidate leftover. Refusing the whole app (and
   not just the data) is the fail-closed side: the bundle of an app with
   hostile metadata does not deserve the automatic flow.
2. **Revalidation at the action boundary** (`validateForExecute`), before
   moving anything: the bundle is a direct child of `AppsRoots` on a clean
   path, and each leftover belongs to the app's own exact-evidence set
   (`candidatePaths`, the SAME source as the plan). A `Plan` built by hand by
   an embedder does not escape.
3. Rule 12 in `docs/SAFETY.md`.

**Tests that lock it in:** `uninstall/traversal_test.go` — hostile bundle IDs
and names refused with `~/Documents` intact; forged leftover and app path
refused by `Execute` without moving even the bundle.

**Outside this ADR (pending):** `Execute` still does not re-check whether the
app started running between the plan and the confirmation; `ExecuteOrphans`
and `core.PurgeRemove` also trust what they receive.

## ADR-016 — The purge funnel decides on its own what is never an artifact (2026-11-19)

**Context:** `core.PurgeRemove` deletes PERMANENTLY and, per ADR-011, sits
outside `AllowedCleanRoots`. Its only own guard was refusing empty, `/` and
SIP prefixes — reproduced in a test: `core.PurgeRemove(home)` deleted the
entire home, and its parent too. `purge.Execute` trusted the `Artifact` it
received (public, hand-buildable) and swallowed errors without oplog. And
`purge_roots` accepted any line: with `~`, the walk (depth 6) descends into
`~/Library` and `~/Documents`, where `build`/`dist`/`vendor` are app or user
data.

**Decisions:**
1. **The funnel holds the list of names.** `core.PurgeArtifactNames` is the
   only list `PurgeRemove` accepts; `purge.Artifacts` becomes just the
   discovery list. Adding a name to discovery changes what shows up, not what
   can be deleted.
2. **`PurgeRemove` requires:** an absolute, canonical path; an artifact name;
   a REAL directory (a symlink with an artifact name is refused, not
   followed); a real location (resolved parent) outside SIP prefixes, outside
   `~/Library`, and that is neither the home nor an ancestor of it. No HOME →
   refusal.
3. **Validated roots (`core.ValidatePurgeRoot`)**: `/`, home, ancestor of the
   home, `~/Library…`, relative and SIP are refused. One bad line aborts the
   whole purge (`ErrUnsafeRoot`) — the same fail-closed rule as the whitelist
   (ADR-008): no "scan the rest". `~` is deliberately no longer a valid root;
   the user lists the project folders.
4. **`Execute` revalidates and records.** It only deletes artifacts strictly
   under the active roots (`ExecuteRoots` for those who discovered with
   `DiscoverRoots`), re-inspects and goes through the funnel; each refusal
   becomes a `skipped` line in the oplog (rule 9), instead of a silent
   `continue`.

**Tests that lock it in:** `core/purge_test.go` (home, home's parent,
`~/Library/…/build`, `src`, `node_modules` symlink → `~/Documents`, relative,
`..`), `purge/purge_test.go` (unsafe roots, forged artifacts, `ExecuteRoots`
vs config roots). Real smoke: the same 82 artifacts discovered before/after
and 0 funnel refusals among the 79 eligible.

**Pending:** an artifact versioned in the parent project's git (e.g. `dist/`
committed by GitHub Actions) is still eligible — `.git` only protects a NESTED
repo.

## ADR-017 — Purge protects artifacts versioned in the parent repo (2026-11-19)

**Context:** pending item from ADR-016. The `.git` protection of ADR-011 only
looks INSIDE the artifact (nested repo). A committed `dist/` (JS GitHub
Actions publish the bundle in the repo), a committed `vendor/` (Go), or a
`build/` with a versioned authored script were eligible and permanently
deleted. Recoverable with `git checkout`, but only if the user notices — and
uncommitted local changes to those files were lost.

**Decisions:**
1. If a repo exists above the artifact (`.git` directory or file, walking up
   to `/`), `git -C <parent> ls-files -z -- <artifact>`; any versioned file →
   protected ("contains files tracked by git").
2. **Fail-closed:** git missing, an error (e.g. `dubious ownership`) or more
   than 10s → protected as "git tracking unverifiable". With no repo above,
   there is no query.
3. Pure read: `GIT_OPTIONAL_LOCKS=0` (does not rewrite the index).
4. It lives in `inspectArtifact`, so preview and the re-inspection in
   `Execute` use the same rule — versioned between preview and action also
   stays.
5. Depends on the `git` binary (like `plutil`/`ps`): it is not a Go
   dependency, so it does not violate ADR-006.

**Tests that lock it in:** `purge/purge_test.go` — committed `dist` protected
and ignored `node_modules` eligible in the same repo; `dist` added to the
index after the preview is not deleted. Real smoke: 79 eligible before and
after, with no measurable time cost.

## ADR-018 — Menu bar app: three surfaces, action only with a fresh preview (2026-11-19)

**Context:** the app only did `clean`, re-measuring everything on every open
(`clean --dry-run` takes ~45 s on a real dev machine) and confirming with a
`confirmationDialog` unrelated in time to the preview. The redesign brings
`purge` and `uninstall --leftovers` to the app.

**Decisions:**
1. **The app still deletes nothing itself**: it calls the CLI, which keeps all
   the guards (ADR-010/011/016/017). Actions in the app = `clean --yes`,
   `purge --yes --older-than X`, `uninstall --leftovers --yes`.
2. **Action only with a FRESH preview (< 5 min)** and two-step inline
   confirmation. The CLI re-discovers at the moment of acting; a half-hour-old
   preview is not what the user is approving. Stale preview → the button
   becomes "Refresh preview". Rule in the store (`TatuStore.canAct`), tested
   with mutation (`StoreTests`).
3. **Confirm arms after 0.6 s** (a double click does not go through) and
   expires in 10 s; changing the preview cancels an open confirmation.
4. **Cached previews** (memory + `~/Library/Caches/TatuBar/previews`) paint the
   UI immediately; those from disk are stale by definition, so they re-measure
   and never authorize action. Re-measuring only after 10 min.
5. **CLI process with a NON-TTY, closed stdin**: if a command runs without
   `--yes`/`--dry-run`, the CLI gate refuses instead of waiting for "SIM".
6. **Glass only on the control layer**, behind `Glass.swift` (the macOS 26 SDK
   compiles Liquid Glass; earlier ones use material). macOS 14+.

**Trade-off:** every open with a stale preview writes dry-runs to the oplog
(ADR-004 records previews). Mitigated by the 10 min threshold; a preview mode
without logging would require revisiting ADR-004 and rule 9.

## ADR-019 — Incident: purge executed code from analyzed repositories (2026-11-20)

**Failure:** the protection of ADR-017 runs `git ls-files` in every repo that
contains an artifact. Git reads the repo's own `.git/config`, and
`core.fsmonitor` is a COMMAND: a downloaded project (zip, tarball, a
colleague's backup) with a malicious `.git/` inside a purge root executed the
attacker's script on any `tatu purge`, including `--dry-run` — and the menu
bar app runs that preview on its own when opened (execution without a click).
`GIT_OPTIONAL_LOCKS=0` did not prevent it. Besides that, inherited
`GIT_DIR`/`GIT_WORK_TREE` (hook, IDE) pointed the query at another repo and
nullified the protection. Found in a security review; reproduced with a
marker file.

**Layer that should have caught it:** ADR-017 itself treated git as a trusted
oracle. Every external process that reads third-party-controlled data is an
attack surface (the same lesson as `Info.plist`, ADR-015).

**Decisions:**
1. The analyzed repo is UNTRUSTED: `--no-optional-locks -c
   core.fsmonitor=false -c core.hooksPath=/dev/null -c
   core.untrackedCache=false` (command-line config beats the repo's).
2. Clean environment: remove every inherited `GIT_*`; `GIT_CONFIG_NOSYSTEM=1`,
   `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_TERMINAL_PROMPT=0`.
3. `WaitDelay` of 1 s: a grandchild holding the pipe does not stretch the
   timeout.
4. General rule: calling an external tool on third-party data requires
   listing and neutralizing what it executes by configuration in that data.

**Tests that lock it in:** `purge/purge_test.go` — fsmonitor configured in the
repo does not run; inherited `GIT_DIR` does not hide a versioned file.

## ADR-020 — Module and distribution at github.com/caduxl007/tatu (2026-11-20)

**Failure:** the Go module, `install.sh` (`REPO`), the README and the install
command shown by the app pointed to `github.com/cadu/tatu`. The project's
repository is `caduxl007/tatu`; `github.com/cadu` is ANOTHER person and
`cadu/tatu` does not exist. Once the README was published, whoever controls
`cadu` could create the repo, and the `curl … | bash` / `go get` would deliver
their code — with a "valid" checksum, because binary and checksum come from
the same origin.

**Decisions:**
1. The module becomes `github.com/caduxl007/tatu` (breaking for embedders;
   v0.x, no release published). Supersedes the paths cited in ADR-012 and
   ADR-014 — their decisions remain in force.
2. `go.mod` is the source of truth: `repo_test.go` requires that the
   installer, README and app point to the same owner/repo and that no
   `github.com/cadu/` is left over.

**Pending:** the repository is still private — the install command only works
once it is public (or with `TATU_BASE_URL`).

## ADR-021 — Paths on APFS: protection compares case-insensitively and by identity (2026-11-20)

**Failure:** default APFS is case-insensitive (`~/library` IS `~/Library`), but
`filepath.EvalSymlinks` preserves the spelling as typed and the guards
compared strings. Reproduced in a security review:
`core.PurgeRemove("~/library/Application Support/App/build")` PERMANENTLY
deleted what the canonical spelling refuses; `ValidatePurgeRoot` accepted
`~/LIBRARY` and the home itself in another case (the walk would scan
`~/Library`); and the whitelist `~/Library/Caches/yarn` did not protect the
real folder `Yarn`.

**Layer that should have caught it:** the comparison primitive. The clean
allowlist already failed on the safe side (different spelling = refusal); the
checks that PROTECT by "is inside" failed open.

**Decisions:**
1. `core.PathWithin` is the "is inside" primitive for everything that
   protects: it compares case-insensitively (conservative — on a
   case-sensitive volume it at most over-protects) and, for what exists, by
   `os.SameFile` on the ancestors (covers Unicode normalization).
2. Used in the purge funnel (home, home ancestors, `~/Library`, SIP prefixes
   case-insensitively) and in the whitelist overlap.
3. Rule: a check that REFUSES/PROTECTS never compares paths by exact string;
   an allowlist that PERMITS may (it errs on the safe side).

**Tests that lock it in:** `core/purge_test.go` (case variants refused in the
funnel and in the roots), `clean/whitelist_test.go` (entry `yarn` protects
`Yarn`), `core/pathguard_test.go` (`PathWithin` edge cases).

## ADR-022 — Incident: a disk preview authorized action in the app (2026-11-20)

**Failure:** ADR-018 (item 4) promised that a preview restored from disk never
authorizes action, but the restore used the file's date as freshness: reopen
the app in < 5 min and the confirm button became active. The saved Projects
preview also did not store the age (`--older-than`): with 90 days on screen
and the app reopened within 7 days, the action ran
`purge --yes --older-than 7d` — deleting MORE than what was shown. Changing
the age quickly had the same effect in memory (the result that arrived last
won), and a cache dated in the future stayed "fresh" forever. Found in a
security review; the existing test only covered a reopen one hour later.

**Decisions (complement ADR-018):**
1. `Loadable.updatedAt` is display-only; `actionableAt` exists only for a
   preview measured IN THIS run — it is the only field that authorizes action.
2. Every preview stores the arguments that produced it; `canAct` requires them
   to match the current ones, and a result for superseded arguments is
   discarded without touching state.
3. Disk cache indexed by (section, arguments).
4. Negative age (clock went back / backup cache) = stale.
5. A refusal in `perform` becomes a message ("refresh the preview"), never
   silence.

**Tests that lock it in:** `PreviewAuthorizationTests` — reopening after 1 min
does not authorize; a preview for a different age does not appear;
out-of-order results keep only the current age; a cache dated in the future is
stale; the refusal explains itself.

## ADR-023 — Orphans: full inventory and no Preferences (2026-11-20)

**Failure:** `uninstall --leftovers` built the list of installed apps only
from `Contents/Info.plist` of DIRECT children of the roots, compared bundle
IDs case-sensitively and scanned Preferences. In a security review (with a
probe) it flagged as orphan — and offered to send to the Trash — data of
INSTALLED apps: a Setapp app (`/Applications/Setapp/…`), an iOS app on the Mac
(no `Contents/`), `dev.zed.zed` with Zed installed as `dev.zed.Zed`, domains
that are not apps (`com.microsoft.office`, `org.cups.PrintingPrefs`). On the
real machine, `com.raycast.shared` showed up with Raycast installed.
`Containers/<id>` is the entire data of a sandboxed app.

**Decisions:**
1. Inventory = recursive scan of the roots (3 levels, without entering `.app`)
   + iOS apps (`Wrapper/*.app/Info.plist`) + Spotlight (`mdfind` of app
   bundles + a single `mdls`). Spotlight adds, and is never the only source;
   injectable (`SpotlightBundleIDs`) for hermetic tests.
2. Bundle ID compared case-insensitively.
3. Preferences out of the orphan search: KB of gain, higher risk.
4. A manufacturer with an installed app (first two labels) protects the
   candidate — the prefix is used only to REFUSE (the safe direction of
   ADR-010).

**Real result:** 45 → 12 candidates, the same 1.7 GB recoverable.

**Residual risk:** caches of command-line tools (`org.swift.swiftpm`) and
directories named after an SDK (`com.bugsnag.Bugsnag`) still show up: no app
has an inventory that claims them. They are small and go to the Trash
(reversible).

**Tests that lock it in:** `uninstall/orphans_test.go`.

## ADR-024 — Release chain: tested script, SHA pinning, attestation, supported Go (2026-11-20)

**Context (security review):** (1) CI wrote `dist/tatu-…` into
`checksums.txt` while `install.sh` looks for the bare name — no install via
`curl | bash` worked (it failed closed and pushed users toward an unverified
manual download); (2) the release job, with `contents: write`, ran
`softprops/action-gh-release@v2` and other actions by TAG (mutable); (3) the
checksum came from the same origin as the binary — integrity, not authorship;
(4) Go 1.24 out of support, with 2 CVEs reachable in the binary
(`encoding/xml` without a recursion limit, reading third-party `Info.plist`);
(5) the installer did not force HTTPS, did not validate the version and ran
halfway if the download was interrupted.

**Decisions:**
1. `scripts/release.sh` is the single source of binaries + checksums (CI and
   tests); `scripts/test-install.sh` runs `install.sh` end to end against a
   local release (`file://`) in CI: an intact one installs; a tampered one,
   one without a checksum, `http://`, a malformed version and a truncated
   script are refused.
2. Builds with `CGO_ENABLED=0 -trimpath -buildvcs=false`, identical on both
   architectures.
3. Actions pinned by SHA; `gh release create` in place of the third-party
   action; `persist-credentials: false`; no cache in the release job.
4. Provenance attestation (`actions/attest-build-provenance`); verification
   documented (`gh attestation verify`). The installer does not yet require
   it — it depends on an authenticated `gh` on the user's machine.
5. `go 1.25.0` minimum + `toolchain go1.26.11`; `govulncheck` on the code
   (check) and on the binaries (release). `govulncheck` version pinned.
6. Installer: body in `main()`, curl `--proto =https --tlsv1.2` (also on
   redirect; `file://` only for an explicit local mirror), version `vX.Y.Z`.

**Pending:** Developer ID signing + notarization (binary and app).

## ADR-025 — Purge: the permitted area is an allowlist (2026-11-20)

**Context (security review):** `ValidatePurgeRoot` and the funnel only refused
SIP, `~/Library` and the home/ancestors — a blocklist. They accepted
`/Applications` (node_modules inside Electron apps: idle, outside git,
eligible — deleting breaks the app), `/opt/homebrew` and `/usr/local` (global
packages), `/Users/Shared` and the whole `~/Documents` (where "build"/"dist"
is user-authored data). Supersedes item 2 of ADR-016 on this point.

**Decisions:**
1. The funnel and the roots only accept a path strictly inside the home, or in
   a subfolder of an external volume (`/Volumes/<volume>/<folder>`; the volume
   root is not accepted).
2. Nothing inside an `.app` bundle (any component), anywhere.
3. A root cannot be an entire standard folder (Documents, Desktop, Downloads,
   Pictures, Movies, Music, Public, Applications); an explicit subfolder
   (`~/Documents/code`) is valid.

**Tests that lock it in:** `core/purge_test.go`
(`TestPurgeRootsAreAnAllowlist`,
`TestPurgeRemoveRefusesOutsideAllowedAreas`). Real smoke unchanged (79).

## ADR-026 — Purge requires project context and protects uncommitted work (2026-11-20)

**Context (security review, with a probe):** (1) `build`, `dist`, `target`,
`vendor`, `.build` are generic names: a Go package `internal/build` outside
git and idle was eligible for permanent deletion; (2) the `ls-files` of
ADR-017 only protected VERSIONED files — a new file, neither versioned nor
ignored, inside `build/` (uncommitted work) was deleted.

**Decisions:**
1. A generic name is only an artifact with the tool's project file next to it
   (`package.json`, `Cargo.toml`, `go.mod`, `Package.swift`, `pom.xml` etc. —
   `projectMarkers` table). `node_modules`/`.next`/`.turbo` are specific and do
   not need it.
2. Inside a repo, a single query `git ls-files -t --cached
   --others --exclude-standard` (with the hardening of ADR-019): `H` =
   versioned → stays; `?` = new and not ignored → stays. Only what the project
   IGNORES (declared build output) is eligible.

**Real effect:** 79 → 78 eligible; the protected one is a `dist/` that the
repo does not ignore — tatu does not distinguish build output from work;
adding it to `.gitignore` resolves it.

**Tests that lock it in:** `purge/purge_test.go`
(`TestGenericArtifactNeedsProjectMarker`,
`TestUntrackedUnignoredFilesInRepoAreProtected`).

## ADR-027 — Incident: clean deleted its own operations.log; a true oplog (2026-11-20)

**Failure:** the default target `user-logs` cleans the children of
`~/Library/Logs` — and operations.log lives in `~/Library/Logs/tatu/`. Every
real cleaning deleted the entire audit history, and subsequent writes failed
silently because `Append` swallowed the error. It stayed invisible because no
test checked the log AFTER a real cleaning and because a log failure did not
show up anywhere. It was revealed by the very oplog-failure warning
introduced here (the `--yes` test started failing).

In the same review: a refused child in the middle of a clean target aborted
the rest and recorded 0 bytes even after deleting part of it; in purge, a
deletion interrupted midway was recorded as "kept".

**Layer that should have caught it:** rule 9 ("a log failure warns, does not
silence") had no mechanism — `Append` returned an error that nobody read.

**Decisions:**
1. `core.OpLogDir` is claimed by tatu itself: targets above it neither measure
   nor clean it, and the funnel (`RemoveCleanPathIn`/`TrashCleanPathIn`)
   refuses the directory and any ancestor of it.
2. `OpLog.Err()` keeps the first write failure; clean, purge, uninstall and
   `--leftovers` end with an error (exit code ≠ 0) if the history is
   incomplete. Log at 0600, directory at 0700.
3. Clean: a refused child is recorded and the loop continues; the target's
   record carries the bytes actually deleted.
4. Purge: a removal that stops midway writes `action: "partial"` and returns
   `core.ErrPartialRemoval` — never "kept".

**Tests that lock it in:** `clean/clean_test.go`
(`TestCleanNeverDeletesItsOwnOperationsLog`,
`TestRefusedChildDoesNotHideWhatWasDeleted`), `core/pathguard_test.go`
(`TestFunnelRefusesOwnOplogDir`), `core/purge_test.go` (partial, write
failure), `cmd/tatu/gate_test.go` (`TestOplogFailureIsReported`).

## ADR-028 — App: binary chosen by fixed order and trust, not by date (2026-11-20)

**Context (security review):** the app runs `tatu` with `--yes`. The rule "the
most recent among ~/.local/bin, /opt/homebrew/bin and /usr/local/bin wins"
(introduced so an old binary in /usr/local/bin would not shadow reinstalls)
let a `tatu` planted with a forged date in a directory writable by other
administrators (`/opt/homebrew/bin` is `drwxrwxr-x admin`) beat the installed
one. `TATU_BIN` was honored in release (`launchctl setenv` by any process of
the user).

**Decisions:**
1. Fixed order: `~/.local/bin` (installers) → `/opt/homebrew/bin` →
   `/usr/local/bin`. Date decides nothing.
2. Only an executable counts whose file and folders (the link's and the
   resolved target's) belong to the user or root and are not writable by
   group/others (`Tatu.isTrustedExecutable`). No trusted candidate = the app
   shows "not installed".
3. `TATU_BIN` only in debug builds and only an absolute path.

**Pending:** with signed releases (Developer ID), verify the binary's
signature against the team.

## ADR-029 — English as the single project language (2026-12-04)

**Context:** the project was written in Portuguese (comments, docs, CLI and app
messages) while preparing to become a public repository. A mixed-language
codebase is hard for outside reviewers to audit, and this is a tool that
deletes files: reviewers must be able to read the safety rules, the ADRs and
the refusal messages without translating them.

**Decisions:**
1. Code comments, documentation, ADRs, CLI messages, installer output, app UI
   text and test messages are in English. Commit messages already were.
2. ADRs 001–028 were translated, not rewritten: no decision, rationale or
   status changed. Historical names (`cmm`, `github.com/cadu/tatu`) are kept
   where an ADR describes them.
3. Machine-readable contracts did not change: JSON keys, flag and subcommand
   names, oplog fields and `mode` values. The menu bar app only matches
   English identifiers (`reason` prefixes such as `refused`, `leftover:`,
   `purge:artifact`), so it is unaffected.
4. App number and date formatting moved from `pt_BR` to `en_US` (decimal
   point, English month names).

5. The typed confirmation word on a TTY changes from `SIM` to `YES`. The gate
   is otherwise identical: the whole trimmed line must equal `YES` exactly.
   `yes`, `Yes`, `Y`, `YES junk` and the old `SIM` all abort, and
   non-interactive runs still refuse without `--yes`. Wherever ADR-003,
   ADR-013 and ADR-018 say `SIM`, read `YES`; those ADRs are left as written
   and this one supersedes them on this point.

**Consequences:** user-visible CLI and app text changed language, which is a
behavior change recorded in the CHANGELOG. Scripts that grep Portuguese CLI
output must be updated, and muscle memory for typing `SIM` now aborts
(safely, with no deletion). Strings asserted by tests were translated together
with their tests.

## Pending (decide before publishing/evolving)

- Purge/clean age uses only mtime: npm and extractors preserve an old mtime
  (an artifact installed yesterday looks old). `max(mtime, ctime)` would be
  more conservative, but ctime cannot be adjusted in tests — another testing
  strategy is needed first.
- Developer ID signing + notarization (CLI and app); with it, the app can
  verify the binary's signature (ADR-028) and the installer can require the
  attestation (ADR-024).
- Oplog: one record per target (not per file), no rotation and read in full
  by `history`; define rotation and `history --limit`.
- Orphans: caches of command-line tools and SDK-named folders still show up
  (ADR-023).

- Cleaning with exclusions (whitelist inside the target) — only with
  selective-deletion tests (see ADR-008).
- Privileged helper (SMAppService) for system caches.
