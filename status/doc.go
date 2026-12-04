// Package status collects system health metrics (read-only): disk via
// Statfs, memory via vm_stat. Collect degrades (collect_errors) instead of
// failing; Watch emits periodic NDJSON snapshots, with a cached hostname
// and a clamped interval.
package status
