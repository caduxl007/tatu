// Package tatu is a Go library for safe macOS cleanup: safe-delete with an
// allowlist, bundle-evidence uninstall, artifact purge and read-only
// metrics. Single binary, zero external dependencies.
//
// # Philosophy
//
// The library deletes files on users' machines; that is why the safety
// invariants live INSIDE the packages — no consumer (CLI, menu bar app,
// embedder) can bypass them:
//
//   - every deletion goes through the funnel in [github.com/caduxl007/tatu/core]
//     (pathguard allowlist + Trash + operations.log);
//   - the user's whitelist is loaded inside clean.Plan —
//     unreadable/malformed aborts the cleanup (fail-closed);
//   - leftover matching is exact by bundle ID or name — never
//     vendor prefix or wildcard.
//
// # Getting started
//
// Cleanup (preview before anything — always):
//
//	plan, err := clean.Plan(clean.DefaultTargets())
//	// review plan[i].Size / .Whitelisted / .Error
//	total, _ := clean.Execute(plan, /*dryRun*/ true, log)
//
// With injection (embedders, without depending on $HOME):
//
//	opts := clean.Options{
//	    HomeDir:       "/Users/foo",
//	    WhitelistPath: "/etc/myapp/whitelist",
//	    OlderThan:     30 * 24 * time.Hour,
//	}
//	plan, err := clean.PlanWithOpts(ctx, targets, opts)
//
// # Packages
//
//   - core: deletion funnel (pathguard, trash, oplog, sentinels)
//   - clean: cache cleanup plan with whitelist and age rules
//   - scan: concurrent measurement with deadline and partial status
//   - purge: rebuildable project artifacts with safeguards
//   - uninstall: uninstallation with leftovers by exact evidence
//   - status: read-only metrics and NDJSON watch
//   - ui: terminal feedback (TTY-only; pipes stay clean)
//
// # Versioning
//
// Module versioned by SemVer tags (v0.x = unstable API). See
// docs/SAFETY.md for the full safety contract and
// docs/DECISIONS.md for the architecture decisions.
package tatu
