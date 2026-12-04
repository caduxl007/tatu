package uninstall

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/caduxl007/tatu/core"
)

// SystemAppsRoots complement AppsRoots when building the set of INSTALLED
// bundle IDs for orphan detection: a leftover of a system app must not be
// treated as an orphan just because it is not in /Applications.
var SystemAppsRoots = []string{"/System/Applications", "/Applications"}

// PlanMulti builds plans for several apps (batch from the interactive picker).
// The sibling guard lives here: if another COPY of the same bundle ID is
// still installed, personal data is marked as shared and stays.
type PlanMulti struct {
	Plans []*Plan `json:"plans"`
	// SharedData: bundle IDs with more than one installed copy; data stays.
	SharedData map[string]bool `json:"shared_data_bundle_ids,omitempty"`
	TotalBytes int64           `json:"total_bytes"`
}

// PlanMultiOf builds the batch for the given bundle IDs. Unknown IDs
// produce a Plan with a Refusal (the batch doesn't die over one bad item).
func PlanMultiOf(bundleIDs []string, withData bool) *PlanMulti {
	return PlanMultiOfApps(ListApps(), bundleIDs, withData)
}

// PlanMultiOfApps is PlanMultiOf reusing an already-made listing (the picker
// already scanned; rescanning caused seconds of frozen screen between
// enter and the confirmation prompt).
func PlanMultiOfApps(apps []App, bundleIDs []string, withData bool) *PlanMulti {
	installed := map[string]int{}
	byID := map[string][]App{}
	for _, a := range apps {
		installed[a.BundleID]++
		byID[a.BundleID] = append(byID[a.BundleID], a)
	}
	pm := &PlanMulti{SharedData: map[string]bool{}}
	for _, id := range bundleIDs {
		copies, ok := byID[id]
		if !ok {
			// A missing ID becomes a refused plan (visible data), not a silent skip
			pm.Plans = append(pm.Plans, &Plan{
				App:     App{BundleID: id, Name: id},
				Refusal: ErrAppNotFound.Error(),
			})
			continue
		}
		// duplicate copies: prefer the one that is NOT running
		a := copies[0]
		for _, c := range copies {
			if !c.Running {
				a = c
				break
			}
		}
		p := planForApp(a, withData)
		if withData && installed[id] > 1 {
			// Another copy still uses prefs/Application Support/etc:
			// shared data stays (sibling guard).
			pm.SharedData[id] = true
			p.WithData = false
		}
		pm.Plans = append(pm.Plans, p)
		if p.Refusal == "" {
			pm.TotalBytes += p.BundleBytes
			if p.WithData {
				for _, lo := range p.Leftovers {
					pm.TotalBytes += lo.Size
				}
			}
		}
	}
	return pm
}

// Orphan is a leftover whose app is no longer installed.
type Orphan struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // cache/preference/data/container/log
	Size int64  `json:"size"`
}

// orphanRoots: where to look for orphaned bundle IDs. Matching remains
// EXACT (case-sensitive): the file/directory name must EQUAL the bundle ID
// (or <id>.savedState). Preferences are OUT (ADR-023): they yield only KBs
// and are full of domains that are not apps (com.microsoft.office,
// org.cups.PrintingPrefs) — the biggest false-positive risk.
var orphanRoots = []struct {
	dir, ext string
	kind     string
}{
	{"Library/Caches", "", "cache"},
	{"Library/Application Support", "", "data"},
	{"Library/Saved Application State", ".savedState", "container"},
	{"Library/WebKit", "", "container"},
	{"Library/Containers", "", "container"},
	{"Library/Logs", "", "log"},
}

// looksLikeBundleID: reverse-DNS format with ≥3 labels (com.vendor.app), no
// spaces. It is not app matching — it is the CANDIDACY filter (avoids
// sweeping everything). ≥3 labels excludes file names like "default.store"
// and app-named dirs ("Battle.net").
func looksLikeBundleID(name string) bool {
	if !strings.Contains(name, ".") || strings.ContainsAny(name, " /") {
		return false
	}
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
	}
	return true
}

// helperHints: suffixes/words of AUXILIARY bundles (updater, launcher,
// xpc…). If the name contains one of them, it is not an app's main bundle —
// it may belong to an installed app (classic case: Squirrel's <app>.ShipIt).
// Skipping is the safe side.
var helperHints = []string{
	"shipit", "updater", "update", "launcher", "helper", "widget",
	"plugin", "xpc", "service", "agent", "daemon", "cli", "extension",
}

func looksLikeHelperBundle(name string) bool {
	lower := strings.ToLower(name)
	for _, h := range helperHints {
		if strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

// installedPrefixGuard: if the candidate's name HAS an installed bundle as a
// prefix on a label boundary (installed com.microsoft.VSCode, candidate
// com.microsoft.VSCode.ShipIt), it probably belongs to a present app → it
// stays. Prefix is used to REFUSE, never to delete — the safe direction of
// the anti vendor-prefix rule.
func installedPrefixGuard(name string, installed map[string]bool) bool {
	labels := strings.Split(name, ".")
	for i := len(labels) - 1; i > 0; i-- {
		if installed[strings.ToLower(strings.Join(labels[:i], "."))] {
			return true
		}
	}
	return false
}

// FindOrphans returns leftovers of uninstalled apps, with all the
// guards: (a) the bundle ID must not be installed (AppsRoots + system);
// (b) the com.apple.* prefix never (a SAFETY rule — many system daemons
// have a bundle ID without a visible app); (c) exact name matching;
// (d) ≥3 labels + non-helper + no installed-prefix (false-positive
// guards, always closing in the direction of not deleting).
// The caller decides preview/confirm; removal is ALWAYS via the Trash.
func FindOrphans() []Orphan {
	installed := installedBundleIDs(context.Background(), orphanInventoryRoots())
	home, _ := os.UserHomeDir()
	var out []Orphan
	for _, r := range orphanRoots {
		dir := filepath.Join(home, filepath.FromSlash(r.dir))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			base, ok := orphanBase(e.Name(), r.ext)
			if !ok || !isOrphanCandidate(base, installed) {
				continue
			}
			p := filepath.Join(dir, e.Name())
			out = append(out, Orphan{Path: p, Kind: r.kind, Size: dirSize(p)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out
}

// orphanInventoryRoots: AppsRoots + system roots (a leftover of a system
// app is not an orphan just because it is not in /Applications).
func orphanInventoryRoots() []string {
	return append(append([]string{}, AppsRoots...), SystemAppsRoots...)
}

// orphanBase strips the extension expected for the root (.plist, .savedState).
func orphanBase(name, ext string) (string, bool) {
	if ext == "" {
		return name, true
	}
	if !strings.HasSuffix(name, ext) {
		return "", false
	}
	return strings.TrimSuffix(name, ext), true
}

// installedVendorGuard: some app from the SAME vendor (first two labels:
// com.raycast) is installed → the candidate is likely that vendor's shared
// data (com.raycast.shared) and stays. Vendor prefix is used only to
// REFUSE — the safe direction of the ADR-010 rule.
func installedVendorGuard(name string, installed map[string]bool) bool {
	labels := strings.Split(strings.ToLower(name), ".")
	if len(labels) < 3 {
		return false
	}
	vendor := labels[0] + "." + labels[1] + "."
	for id := range installed {
		if strings.HasPrefix(id, vendor) {
			return true
		}
	}
	return false
}

// isOrphanCandidate is the predicate SHARED by FindOrphans and
// ExecuteOrphans: preview and action decide by the same rule.
func isOrphanCandidate(base string, installed map[string]bool) bool {
	if !looksLikeBundleID(base) || strings.HasPrefix(base, "com.apple.") {
		return false
	}
	if looksLikeHelperBundle(base) {
		return false
	}
	return !installed[strings.ToLower(base)] && !installedPrefixGuard(base, installed) &&
		!installedVendorGuard(base, installed)
}

// orphanCheck revalidates an Orphan at the action boundary (Orphan is public):
// a DIRECT child of an orphan root, at a clean path, and still an orphan
// according to the inventory as of NOW (an app reinstalled since the preview stays).
func orphanCheck(o Orphan, home string, installed map[string]bool) error {
	if o.Path != filepath.Clean(o.Path) {
		return fmt.Errorf("orphan %q: non-canonical path", o.Path)
	}
	dir, name := filepath.Split(o.Path)
	dir = filepath.Clean(dir)
	for _, r := range orphanRoots {
		if dir != filepath.Join(home, filepath.FromSlash(r.dir)) {
			continue
		}
		base, ok := orphanBase(name, r.ext)
		if ok && isOrphanCandidate(base, installed) {
			return nil
		}
	}
	return fmt.Errorf("orphan %q refused: not (or no longer) an orphaned leftover by exact evidence", o.Path)
}

func dirSize(p string) int64 {
	var sz int64
	filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, ie := d.Info(); ie == nil {
				sz += info.Size()
			}
		}
		return nil
	})
	return sz
}

// ExecuteOrphans moves orphaned leftovers to the Trash (never permanent)
// and records each action in the oplog. A failure on one item does not stop the others.
func ExecuteOrphans(orphans []Orphan, dryRun bool, log *core.OpLog) (int64, []error) {
	var total int64
	var errs []error
	if len(orphans) == 0 {
		return 0, nil
	}
	// Inventory as of NOW, once per batch; dry-run revalidates the same as the action.
	installed := installedBundleIDs(context.Background(), orphanInventoryRoots())
	home, _ := os.UserHomeDir()
	for _, o := range orphans {
		if err := orphanCheck(o, home, installed); err != nil {
			errs = append(errs, err)
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: o.Path, Reason: "refused: " + err.Error()})
			}
			continue
		}
		if dryRun {
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeDryRun, Action: "removed", Path: o.Path, Bytes: o.Size, Reason: "orphan"})
			}
			total += o.Size
			continue
		}
		if _, err := core.MoveToTrash(o.Path); err != nil {
			errs = append(errs, err)
			continue
		}
		total += o.Size
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: o.Path, Bytes: o.Size, Reason: "orphan"})
		}
	}
	return total, errs
}
