// Package scan measures directory sizes concurrently, with an overall
// deadline and an explicit partial result (scan_status
// complete/partial/unavailable). Entry.ModTime is the most recent
// activity in the subtree — the basis of the age rules. Skip lists avoid
// double-counting subtrees claimed by more specific targets.
package scan
