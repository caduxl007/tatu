// Package clean defines cleanup targets known to be safe and performs the
// cleanup through the safe funnel of the core package.
package clean

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
)

// ErrWhitelistUnreadable is the sentinel for a whitelist that exists but is
// unreadable/malformed: cleanup aborts (fail-closed). Lib consumers can
// handle it with errors.Is.
var ErrWhitelistUnreadable = errors.New("whitelist unreadable")

// Kind groups targets by category (so the UI can group them).
type Kind string

const (
	KindUserCache Kind = "user-cache"
	KindLogs      Kind = "logs"
	KindDevCache  Kind = "dev-cache"
	KindTrash     Kind = "trash"
	KindBrowser   Kind = "browser"
)

// Target is a unit of cleanup. Remove deletes the directory's contents,
// keeping the directory itself (default cache behavior).
type Target struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`
	Path  string `json:"path"` // may use ~
	// Trash: if true, routes to the Trash instead of deleting permanently.
	Trash bool `json:"trash"`
}

// DefaultTargets returns the list of safe targets. Each one is rebuildable
// (cache/generated) or goes to the Trash; none is user-authored data.
// User data that LOOKS like cache is refused by design — e.g.
// ~/.ollama/models are models the user downloaded on purpose.
// Prioritized by measured real-world usage (ADR-009): Yarn, pnpm, Playwright,
// Xcode DerivedData are the biggest space winners on dev machines.
func DefaultTargets() []Target {
	return []Target{
		{ID: "user-cache", Kind: KindUserCache, Label: "User app cache", Path: "~/Library/Caches"},
		{ID: "xcode-derived", Kind: KindDevCache, Label: "Xcode DerivedData", Path: "~/Library/Developer/Xcode/DerivedData"},
		{ID: "yarn-cache", Kind: KindDevCache, Label: "Yarn cache", Path: "~/Library/Caches/Yarn"},
		{ID: "pnpm-store", Kind: KindDevCache, Label: "pnpm store", Path: "~/Library/pnpm/store"},
		{ID: "playwright", Kind: KindDevCache, Label: "Playwright browsers", Path: "~/Library/Caches/ms-playwright"},
		{ID: "chrome-cache", Kind: KindBrowser, Label: "Chrome cache", Path: "~/Library/Caches/Google"},
		{ID: "arc-cache", Kind: KindBrowser, Label: "Arc cache", Path: "~/Library/Caches/Arc"},
		{ID: "user-logs", Kind: KindLogs, Label: "User app logs", Path: "~/Library/Logs"},
		{ID: "npm-cache", Kind: KindDevCache, Label: "npm cache", Path: "~/Library/Caches/npm"},
		{ID: "go-cache", Kind: KindDevCache, Label: "Go build cache", Path: "~/Library/Caches/go-build"},
		{ID: "homebrew-cache", Kind: KindDevCache, Label: "Homebrew downloads", Path: "~/Library/Caches/Homebrew"},
	}
}

// PlanItem is a measured target, ready for review (what --dry-run shows).
type PlanItem struct {
	Target      Target    `json:"target"`
	Size        int64     `json:"size"`
	Files       int64     `json:"files"`
	ModTime     time.Time `json:"mod_time,omitempty"` // most recent activity of what goes in
	Error       string    `json:"error,omitempty"`
	Whitelisted bool      `json:"whitelisted,omitempty"`
}

// Plan measures all targets and returns the reviewable plan.
// Fail-closed: it loads the user's whitelist in here — if it exists but is
// unreadable, Plan fails and no cleanup happens, via CLI or app.
func Plan(targets []Target) ([]PlanItem, error) {
	return PlanWithOpts(context.Background(), targets, Options{})
}

// Options parameterizes plan and execution. OlderThan > 0 filters by
// activity: within a target, only what has been idle for more than
// OlderThan is included (most recent mtime of the subtree). Probe and
// ACTION use the same predicate — what was previewed is exactly what is
// deleted. WhitelistPath and HomeDir allow embedding the lib without
// depending on the host process environment.
type Options struct {
	OlderThan time.Duration
	// OnProgress(label string, e scan.Entry): running total per target.
	OnProgress func(label string, e scan.Entry)
	// WhitelistPath injects the whitelist file (empty = the user default
	// at ~/.config/tatu/whitelist).
	WhitelistPath string
	// HomeDir injects HOME for resolving ~ (empty = environment).
	HomeDir string
}

func (o Options) home() string {
	if o.HomeDir != "" {
		return o.HomeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

// whitelistPath: injected, or ~/.config/tatu/whitelist of the effective home.
func (o Options) whitelistPath() string {
	if o.WhitelistPath != "" {
		return o.WhitelistPath
	}
	if o.HomeDir != "" {
		return filepath.Join(o.HomeDir, ".config", "tatu", "whitelist")
	}
	return WhitelistPath()
}

func (o Options) expand(p string) string {
	return expandHome(o.home(), p)
}

// PlanWithOpts is Plan with Options.
func PlanWithOpts(ctx context.Context, targets []Target, opts Options) ([]PlanItem, error) {
	// Without a trustworthy home there is no locatable whitelist nor valid
	// root: the whole cleanup stops (fail-closed), instead of an "empty whitelist".
	if _, err := core.SafeHome(opts.HomeDir); err != nil {
		return nil, err
	}
	wl, err := loadWhitelistAt(opts.whitelistPath(), opts.home())
	if err != nil {
		return nil, err
	}
	claims := nestedTargets(targets, opts.home())
	items := make([]PlanItem, 0, len(targets))
	for _, t := range targets {
		item := PlanItem{Target: t}
		if err := core.ValidateCleanPathIn(opts.home(), t.Path); err != nil {
			item.Error = "refused: " + err.Error()
			items = append(items, item)
			continue
		}
		if targetRootIsSymlink(opts.home(), t.Path) {
			item.Error = "refused: the target folder is a symlink (preview and action would measure different things)"
			items = append(items, item)
			continue
		}
		if wl.Matches(t.Path) {
			item.Whitelisted = true
			items = append(items, item)
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		root := opts.expand(t.Path)
		var e scan.Entry
		if opts.OlderThan > 0 {
			// With an age filter, measure ONLY the eligible children (one walk) — the
			// full walk of the parent + refilter was 2x the same I/O.
			e = measureEligibleChildren(root, claims[t.ID], opts.OlderThan, opts.home(), func(running scan.Entry) {
				if opts.OnProgress != nil {
					opts.OnProgress(t.Label, running)
				}
			})
		} else {
			e = scan.DirWithSkipsProgress(ctx, root, claims[t.ID], func(running scan.Entry) {
				if opts.OnProgress != nil {
					opts.OnProgress(t.Label, running)
				}
			})
		}
		item.Size, item.Files = e.Size, e.Files
		item.ModTime = e.ModTime
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Size > items[j].Size })
	return items, nil
}

// targetRootIsSymlink: the plan's WalkDir does not follow the root, the
// execution's ReadDir does — with a symlink root, preview ≠ action. Refuse on both sides.
func targetRootIsSymlink(home, p string) bool {
	fi, err := os.Lstat(expandHome(home, p))
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// measureEligibleChildren measures only the direct children idle for more
// than olderThan (a single walk). Files at the target root count by their
// own mtime. onProgress receives the running total per measured child.
func measureEligibleChildren(root string, claims []string, olderThan time.Duration, home string, onProgress func(scan.Entry)) scan.Entry {
	cutoff := time.Now().Add(-olderThan)
	skip := make(map[string]struct{}, len(claims))
	for _, c := range claims {
		skip[expandHome(home, c)] = struct{}{}
	}
	out := scan.Entry{Path: root, IsDir: true}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, de := range entries {
		child := filepath.Join(root, de.Name())
		if _, ok := skip[child]; ok {
			continue
		}
		ce := scan.Dir(child)
		if de.IsDir() {
			if ce.Partial || !ce.ModTime.Before(cutoff) { // same predicate as execution
				continue // too active: stays
			}
		} else {
			if info, ierr := de.Info(); ierr == nil && !info.ModTime().Before(cutoff) {
				continue
			}
		}
		out.Size += ce.Size
		out.Files += ce.Files
		if ce.ModTime.After(out.ModTime) {
			out.ModTime = ce.ModTime
		}
		if onProgress != nil {
			onProgress(out)
		}
	}
	return out
}

// childEligible is the predicate SHARED by preview and deletion: the same
// rule on both sides of the boundary (probe and action use the same
// pattern).
func childEligible(root, child string, olderThan time.Duration) bool {
	if olderThan <= 0 {
		return true
	}
	cutoff := time.Now().Add(-olderThan)
	info, err := os.Stat(child)
	if err != nil {
		return false // cannot verify: does not delete
	}
	if !info.IsDir() {
		return info.ModTime().Before(cutoff)
	}
	e := scan.Dir(child)
	return !e.Partial && e.ModTime.Before(cutoff) // partial: age cannot be verified
}

// nestedTargets indexes, for each target, its DIRECT CHILDREN that contain
// another target (home injectable for embedders). The specific one
// "claims" the subtree: the broad target neither measures nor cleans what
// already has an owner — without this, ~/Library/Caches would count (and
// clean) Yarn/Google/Arc twice. The claim climbs up to the direct child:
// with a target at Caches/Google/Chrome, the broad one skips all of
// Google/ (plan and execution compare direct children; the deep path let
// Google/ be deleted with Chrome inside).
func nestedTargets(targets []Target, home string) map[string][]string {
	claims := make(map[string][]string)
	add := func(id, abs, inner string) {
		rel, err := filepath.Rel(abs, inner)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		child := filepath.Join(abs, strings.Split(rel, string(filepath.Separator))[0])
		for _, c := range claims[id] {
			if c == child {
				return
			}
		}
		claims[id] = append(claims[id], child)
	}
	logDir := core.OpLogDir(home)
	for _, t := range targets {
		abs := expandHome(home, t.Path)
		// the operations.log directory is "claimed" by tatu itself:
		// ~/Library/Logs never measures nor cleans it (ADR-027)
		add(t.ID, abs, logDir)
		for _, other := range targets {
			if other.ID != t.ID {
				add(t.ID, abs, expandHome(home, other.Path))
			}
		}
	}
	return claims
}

// Execute runs a plan. Every deletion goes through core (oplog included).
// Returns bytes freed per item and the total.
func Execute(items []PlanItem, dryRun bool, log *core.OpLog) (int64, map[string]int64) {
	return ExecuteWithOpts(context.Background(), items, dryRun, log, Options{})
}

// ExecuteWithOpts is Execute with Options; age is RE-checked at the
// deletion boundary (childEligible): whatever aged/became active between
// preview and execution is handled by the predicate, not by the stale preview.
func ExecuteWithOpts(ctx context.Context, items []PlanItem, dryRun bool, log *core.OpLog, opts Options) (int64, map[string]int64) {
	targets := make([]Target, len(items))
	for i, it := range items {
		targets[i] = it.Target
	}
	claims := nestedTargets(targets, opts.home())

	home := opts.home()
	freed := map[string]int64{}
	var total int64

	// The whitelist is RE-READ at the action boundary (ADR-008/014): PlanItem
	// is public, and an entry may have been added between the preview and the
	// YES. Unreadable now = nothing is deleted.
	wl, wlErr := loadWhitelistAt(opts.whitelistPath(), home)
	if wlErr != nil && !dryRun {
		for _, it := range items {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: "+wlErr.Error())
		}
		return 0, freed
	}
	for _, it := range items {
		if !it.Whitelisted && wlErr == nil && wl.Matches(it.Target.Path) {
			it.Whitelisted = true
		}
		switch {
		case it.Error != "":
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: "+it.Error)
			continue
		case it.Whitelisted:
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "whitelist")
			continue
		case dryRun:
			logAppendIn(log, home, it.Target, 0, core.ModeDryRun, "")
			total += it.Size
			continue
		}
		if err := ctx.Err(); err != nil {
			return total, freed
		}
		// Revalidation at the action boundary: PlanItem is public and may be
		// hand-built; the funnel decides, not the preview (ADR-014).
		if targetRootIsSymlink(home, it.Target.Path) {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: revalidation: target folder is a symlink")
			continue
		}
		if verr := core.ValidateCleanPathIn(home, it.Target.Path); verr != nil {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: revalidation: "+verr.Error())
			continue
		}
		n, err := cleanTarget(it.Target, claims[it.Target.ID], opts.OlderThan, home, log)
		if err != nil {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, err.Error())
			continue
		}
		mode := core.ModePermanent
		if it.Target.Trash {
			mode = core.ModeTrash
		}
		logAppendIn(log, home, it.Target, n, mode, "")
		freed[it.Target.ID] = n
		total += n
	}
	return total, freed
}

// cleanTarget deletes (or sends to the Trash, with Trash) the eligible
// content, preserving the directory, the claimed subtrees and (with
// OlderThan) the children that are too active. Both modes use the SAME
// loop and the same predicate as the plan: Trash does not move the whole
// root (it would take other targets' subtrees and ignore per-child age).
func cleanTarget(t Target, claims []string, olderThan time.Duration, home string, log *core.OpLog) (int64, error) {
	root := expandHome(home, t.Path)
	whole := scan.DirWithSkips(root, claims)
	if whole.Size == 0 {
		return 0, nil
	}
	skip := make(map[string]struct{}, len(claims))
	for _, c := range claims {
		skip[c] = struct{}{}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	var freed int64
	for _, de := range entries {
		child := filepath.Join(root, de.Name())
		if _, ok := skip[child]; ok {
			continue
		}
		if !childEligible(root, child, olderThan) {
			continue
		}
		ce := scan.Dir(child)
		// Single funnel: RemoveAll/Trash exist only inside core, validated
		// against the allowlist at the moment of action (ADR-014).
		// A refused child (symlink outside, permission) is logged and the
		// loop CONTINUES: stopping here hid what had already been deleted.
		var err error
		if t.Trash {
			_, err = core.TrashCleanPathIn(home, child)
		} else {
			err = core.RemoveCleanPathIn(home, child)
		}
		if err != nil {
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: child,
					Reason: "refused: " + err.Error()})
			}
			continue
		}
		freed += ce.Size
	}
	return freed, nil
}

// logAppendIn logs against the effective home (the injected one or the
// process's). With home "" the ~ became "/Library/…" in the oplog.
func logAppendIn(log *core.OpLog, home string, t Target, n int64, mode core.OpMode, reason string) {
	if log == nil {
		return
	}
	log.Append(core.OpRecord{
		Mode:   mode,
		Action: actionFor(mode),
		Path:   expandHome(home, t.Path),
		Bytes:  n,
		Reason: reason,
	})
}

func actionFor(m core.OpMode) string {
	switch m {
	case core.ModeSkipped:
		return "kept"
	default:
		return "removed"
	}
}

// expandHome resolves ~ against the given home (injection for the lib).
func expandHome(home, p string) string {
	if len(p) > 1 && p[0] == '~' {
		return filepath.Join(home, p[1:])
	}
	return p
}
