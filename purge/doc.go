// Package purge finds rebuildable project artifacts
// (node_modules, target, dist…) with an age rule and protections.
//
// Protections (ADR-011): an artifact with a nested .git, a deploy key or
// an unverifiable age is NEVER eligible. Age = most recent activity
// inside the artifact. Roots are configurable in ~/.config/tatu/purge_roots
// (unreadable = abort, fail-closed) or injected via DiscoverRoots.
// Physical deletion is core.PurgeRemove (funnel + oplog).
package purge
