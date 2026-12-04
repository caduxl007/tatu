// Package uninstall removes apps along with their leftovers, backed by exact
// bundle evidence (ADR-010): exact matching by bundle ID or app name,
// never vendor prefixes or wildcards; everything goes to the Trash; a
// running app is refused; Group Containers are left alone; personal data
// only with WithData. FindOrphans covers apps that are already
// uninstalled, with false-positive guards (ADR-013).
package uninstall
