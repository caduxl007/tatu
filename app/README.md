# TatuBar (menu bar app)

SwiftUI app (macOS 14+) that lives in the menu bar and consumes the
`tatu` binary via JSON — the app never deletes anything on its own.

## Build & run

```sh
make install   # installs the tatu binary the app looks for
make app       # swift build + assembles app/TatuBar/app/TatuBar.app
open app/TatuBar/app/TatuBar.app
```

In dev (debug build), point to the repo binary: `TATU_BIN=$PWD/bin/tatu`.
In release, the app uses the first TRUSTED binary in the order `~/.local/bin`,
`/opt/homebrew/bin`, `/usr/local/bin`: file and folders owned by you or root,
not writable by group/others (ADR-028). `/opt/homebrew/bin` is writable by
the admin group and therefore does not qualify. Tests: `swift test` in
`app/TatuBar`.

## Screens

Home (disk + what can safely be reclaimed) → Caches · Projects · Removed
apps · History. Each section shows the CLI preview and has ONE action,
with the consequence written on the bar (deletes forever / goes to the
Trash). Shortcuts: ⌘R refreshes, ⌘[ goes back, Esc cancels the confirmation.

## Design

- **Liquid Glass (macOS 26)** only on the control layer that floats over
  the content — buttons and the action bar; lists and the gauge are content
  and never get glass. Everything goes through `Glass.swift`: it compiles
  real glass with the macOS 26 SDK (Xcode 26, `#if compiler(>=6.2)`) and
  falls back to a material on earlier SDKs/systems.
- **Shell:** the disk gauge has the armadillo's 9 bands — shell
  = used, light plates = reclaimable, track = free.
- **Mascot palette** (`Theme.swift`): rust for permanent actions,
  slate for reversible ones (Trash). Text uses system colors.
- **Inline confirmation:** the main button becomes [Cancel | Confirm]
  (glass morph); confirm only arms after 0.6 s and expires after 10 s.

## Contract with the CLI

- **Preview-first and a fresh preview (ADR-018):** `--yes` is only sent with
  a preview less than 5 min old, confirmed on the bar. A stale preview turns
  the button into "Refresh preview".
- **Performance:** previews are cached in memory and in
  `~/Library/Caches/TatuBar/previews` (they paint immediately on open; they
  arrive stale, so they re-measure in the background and never authorize an
  action); only what is older than 10 min is re-measured; sections run in
  parallel; no persistent process.
- **Decoder:** `convertFromSnakeCase`; Go `null` arrays become empty.
  `Tests/TatuBarTests/Fixtures` are real CLI outputs — if the JSON changes,
  the test breaks.
- A CLI error is shown with its own message (stderr), not as "failed".
- With no installed binary, the app shows how to install it instead of failing silently.

## Screenshots in dev

Debug builds only: `TATU_BAR_PREVIEW=<home|caches|projects|orphans|history|confirm|missing>`
`TATU_BAR_SCHEME=<light|dark>` `TATU_BAR_SHOT=/path.png` opens the screen
in an off-screen window, waits for the data and saves the capture.

## Distribution (future)

Today: ad-hoc signing, local use. To distribute: Developer ID +
notarization, and any permissions (Full Disk Access) handled per flow, each
requested at the moment of use, never ahead of time.
