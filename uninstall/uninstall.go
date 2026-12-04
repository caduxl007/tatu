// Package uninstall removes apps along with their leftovers, backed by exact
// bundle evidence. Rules (ADR-010): exact matching by bundle ID or exact
// app name — never vendor prefixes or wildcards; everything goes to the
// Trash; a running app is refused; Group Containers are skipped (shared).
package uninstall

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
)

// AppsRoots are the only places where .app bundles may be uninstalled.
// A variable (not a const) so tests run hermetically — production uses the default.
// Library embedders can inject roots via ListAppsInRoots.
var AppsRoots = []string{"/Applications", "~/Applications"}

// ErrAppNotFound is the sentinel for a bundle ID missing from the app roots.
var ErrAppNotFound = errors.New("app not found")

// App is an installed .app bundle.
type App struct {
	Name       string `json:"name"`
	BundleID   string `json:"bundle_id"`
	Executable string `json:"executable,omitempty"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Running    bool   `json:"running"`
}

// LeftoverKind classifies the orphaned file tied to the app.
type LeftoverKind string

const (
	LeftoverData      LeftoverKind = "data"       // Application Support
	LeftoverCache     LeftoverKind = "cache"      // Caches
	LeftoverPref      LeftoverKind = "preference" // Preferences
	LeftoverLog       LeftoverKind = "log"        // Logs
	LeftoverContainer LeftoverKind = "container"  // Containers/WebKit/SavedState
)

// Leftover is a path tied to the app by exact evidence.
type Leftover struct {
	Path     string       `json:"path"`
	Kind     LeftoverKind `json:"kind"`
	Size     int64        `json:"size"`
	Evidence string       `json:"evidence"` // "bundle-id" | "app-name"
}

// readInfoPlist converts to XML (via plutil; never parse `plutil -p`
// output, which is unstable) and extracts the bundle ID and executable.
// Sequential decoder: the current key captures the NEXT <string>, without
// depending on index alignment between parallel lists.
func readInfoPlist(appPath string) (bundleID, executable string, err error) {
	return readInfoPlistFile(filepath.Join(appPath, "Contents", "Info.plist"))
}

// readInfoPlistFile reads an Info.plist at any path (iOS apps on the
// Mac keep theirs in Wrapper/<name>.app/Info.plist).
func readInfoPlistFile(plistPath string) (bundleID, executable string, err error) {
	if _, statErr := os.Stat(plistPath); statErr != nil {
		return "", "", fmt.Errorf("no Info.plist: %w", statErr)
	}
	out, err := exec.Command("plutil", "-convert", "xml1", "-o", "-", plistPath).Output()
	if err != nil {
		return "", "", fmt.Errorf("plutil: %w", err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(out)))
	// Only the ROOT dict counts: plutil sorts keys, and a CFBundleIdentifier
	// from a nested dict (NSExtension…) came later and overrode the top-level one.
	// depth = dict nesting depth; the top-level key counts only if the NEXT
	// element is a <string> (array/dict/bool consume the key).
	depth := 0
	currentKey := ""
	for {
		tok, terr := dec.Token()
		if terr != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case t.Name.Local == "key" && depth == 1 && currentKey == "":
				var k string
				if dec.DecodeElement(&k, &t) == nil {
					currentKey = k
				}
			case t.Name.Local == "string" && depth == 1 && currentKey != "":
				var v string
				if dec.DecodeElement(&v, &t) == nil {
					switch currentKey {
					case "CFBundleIdentifier":
						bundleID = v
					case "CFBundleExecutable":
						executable = v
					}
				}
				currentKey = ""
			default:
				if depth == 1 {
					currentKey = "" // non-string value of the top-level key
				}
				if t.Name.Local == "dict" {
					depth++
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				depth--
			}
		}
	}
	if bundleID == "" {
		return "", "", fmt.Errorf("no CFBundleIdentifier in Info.plist")
	}
	return bundleID, executable, nil
}

// ListApps returns the apps installed under AppsRoots.
// Apps without a valid Info.plist are skipped (they cannot be uninstalled
// safely). Bundles are measured in PARALLEL (bounded): 47 apps measured
// serially took ~10s; the walk is metadata I/O and parallelizes well.
func ListApps() []App {
	return ListAppsInRoots(context.Background(), AppsRoots)
}

// ListAppsInRoots is ListApps with an injected context and roots (library
// use): cancellable, and independent of the package var.
func ListAppsInRoots(ctx context.Context, roots []string) []App {
	return listApps(ctx, roots, true)
}

// installedBundleIDs is the LIGHT inventory (Info.plist only, without
// measuring bundles or reading the process list) used to decide orphans —
// in FindOrphans and again at the action boundary in ExecuteOrphans.
func installedBundleIDs(ctx context.Context, roots []string) map[string]bool {
	installed := map[string]bool{}
	for _, id := range inventoryBundleIDs(ctx, roots) {
		installed[strings.ToLower(id)] = true // APFS/LaunchServices: case does not distinguish apps
	}
	for _, id := range SpotlightBundleIDs() {
		installed[strings.ToLower(id)] = true
	}
	return installed
}

// inventoryDepth: how many folder levels (non-.app) to descend into the
// roots — /Applications/Setapp, /Applications/Utilities, user folders.
const inventoryDepth = 3

// inventoryBundleIDs walks the roots recursively (without entering .app)
// and reads each app's bundle ID — including iOS apps on the Mac, which
// have no Contents/ and keep the Info.plist in Wrapper/<name>.app/.
func inventoryBundleIDs(ctx context.Context, roots []string) []string {
	var plists []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil || ctx.Err() != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if !e.IsDir() {
				continue
			}
			if strings.HasSuffix(e.Name(), ".app") {
				plists = append(plists, filepath.Join(p, "Contents", "Info.plist"))
				if wrapped, _ := filepath.Glob(filepath.Join(p, "Wrapper", "*.app", "Info.plist")); len(wrapped) > 0 {
					plists = append(plists, wrapped...)
				}
				continue
			}
			if depth > 1 {
				walk(p, depth-1)
			}
		}
	}
	for _, r := range roots {
		walk(expand(r), inventoryDepth)
	}

	ids := make([]string, len(plists))
	sem := make(chan struct{}, maxParallel())
	var wg sync.WaitGroup
	for i, pl := range plists {
		wg.Add(1)
		go func(i int, pl string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if id, _, err := readInfoPlistFile(pl); err == nil {
				ids[i] = id
			}
		}(i, pl)
	}
	wg.Wait()
	return ids
}

// SpotlightBundleIDs queries LaunchServices/Spotlight for apps ANYWHERE
// (another volume, ~/Downloads). It adds to the inventory — it is never the
// only source (Spotlight may be turned off). A variable for tests.
var SpotlightBundleIDs = spotlightBundleIDs

func spotlightBundleIDs() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	paths, err := exec.CommandContext(ctx, "mdfind", "-0", "kMDItemContentType == 'com.apple.application-bundle'").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, p := range strings.Split(string(paths), "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return nil
	}
	// a single mdls for all of them: values separated by NUL
	args := append([]string{"-name", "kMDItemCFBundleIdentifier", "-raw", "-nullMarker", ""}, files...)
	out, err := exec.CommandContext(ctx, "mdls", args...).Output()
	if err != nil {
		return nil
	}
	var ids []string
	for _, id := range strings.Split(string(out), "\x00") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// listApps lists bundles with a valid Info.plist; measure=false skips
// size measurement and the running state.
func listApps(ctx context.Context, roots []string, measure bool) []App {
	var procs processSnapshot
	if measure {
		procs = takeSnapshot()
	}

	type slot struct {
		rootIdx int
		app     App
		ok      bool
	}
	var candidates []struct {
		rootIdx int
		path    string
	}
	for ri, root := range roots {
		entries, err := os.ReadDir(expand(root))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".app") {
				candidates = append(candidates, struct {
					rootIdx int
					path    string
				}{ri, filepath.Join(expand(root), e.Name())})
			}
		}
	}

	slots := make([]slot, len(candidates))
	sem := make(chan struct{}, maxParallel())
	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(i int, c struct {
			rootIdx int
			path    string
		}) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			sem <- struct{}{}
			defer func() { <-sem }()
			bundleID, executable, err := readInfoPlist(c.path)
			if err != nil {
				return // no bundle evidence: not uninstallable
			}
			var size int64
			if measure {
				size = scan.Dir(c.path).Size
			}
			slots[i] = slot{c.rootIdx, App{
				Name:       strings.TrimSuffix(filepath.Base(c.path), ".app"),
				BundleID:   bundleID,
				Executable: executable,
				Path:       c.path,
				Size:       size,
				Running:    measure && procs.running(c.path, executable),
			}, true}
		}(i, c)
	}
	wg.Wait()

	var apps []App
	for _, s := range slots { // stable order: roots in declared order
		if s.ok {
			apps = append(apps, s.app)
		}
	}
	return apps
}

// ProcessPaths lists the executable path of each process (`ps -axo
// comm=` on macOS gives the full path). A variable for hermetic tests.
var ProcessPaths = func() ([]string, error) {
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

// processSnapshot: the process list, read ONCE per operation.
type processSnapshot struct {
	paths []string
	err   error
}

func takeSnapshot() processSnapshot {
	paths, err := ProcessPaths()
	return processSnapshot{paths, err}
}

// running is fail-closed: list unavailable = "may be running". It counts
// any process executing from INSIDE the bundle (helpers, login items, apps
// without CFBundleExecutable) and, for compatibility, the executable by
// exact name (string equality, never regex — the bundle controls the name).
func (ps processSnapshot) running(appPath, executable string) bool {
	if ps.err != nil {
		return true
	}
	for _, p := range ps.paths {
		if executable != "" && filepath.Base(p) == executable {
			return true
		}
		if underFold(p, appPath) {
			return true
		}
	}
	return false
}

// underFold: p is under dir, case-insensitively. Paths from `ps` and from
// bundles are already canonical — this skips core.PathWithin's per-ancestor
// os.Stat (hundreds of processes × each app).
func underFold(p, dir string) bool {
	dir = strings.TrimSuffix(dir, "/") + "/"
	return len(p) >= len(dir) && strings.EqualFold(p[:len(dir)], dir)
}

// candidate defines where to look and with what evidence.
// Always an EXACT name/ID; never a vendor prefix.
type candidate struct {
	dir      string
	suffix   string // suffix of the file/directory name
	kind     LeftoverKind
	byBundle bool // true = matches the bundle ID; otherwise matches the app name
}

// safeComponent: the bundle ID and app name come from the app's OWN data
// (Info.plist, .app file name) and become file names under the leftover
// roots. They must be exactly ONE path component — no "/", no "." / "..",
// non-empty — otherwise "../../Documents" becomes ~/Documents (ADR-015).
func safeComponent(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\x00")
}

// candidatesFor returns the leftovers that exist on disk.
func candidatesFor(app App) []Leftover {
	var out []Leftover
	for _, c := range candidatePaths(app) {
		if _, err := os.Stat(c.Path); err != nil {
			continue
		}
		c.Size = scan.Dir(c.Path).Size
		out = append(out, c)
	}
	return out
}

// candidatePaths returns ALL leftover paths that the app's exact evidence
// allows (whether they exist or not). It is the same source for the plan and
// for revalidation in Execute. Unsafe bundle ID or name → no candidates.
func candidatePaths(app App) []Leftover {
	home := expand("~")
	name := app.Name
	id := app.BundleID
	if !safeComponent(name) || !safeComponent(id) {
		return nil
	}
	cands := []candidate{
		{dir: "Library/Application Support", suffix: name, kind: LeftoverData},
		{dir: "Library/Application Support", suffix: id, kind: LeftoverData, byBundle: true},
		{dir: "Library/Caches", suffix: id, kind: LeftoverCache, byBundle: true},
		{dir: "Library/Caches", suffix: name, kind: LeftoverCache},
		{dir: "Library/Preferences", suffix: id + ".plist", kind: LeftoverPref, byBundle: true},
		{dir: "Library/Logs", suffix: name, kind: LeftoverLog},
		{dir: "Library/Saved Application State", suffix: id + ".savedState", kind: LeftoverContainer, byBundle: true},
		{dir: "Library/WebKit", suffix: id, kind: LeftoverContainer, byBundle: true},
		{dir: "Library/Containers", suffix: id, kind: LeftoverContainer, byBundle: true},
	}
	var out []Leftover
	for _, c := range cands {
		ev := "app-name"
		if c.byBundle {
			ev = "bundle-id"
		}
		out = append(out, Leftover{
			Path:     filepath.Join(home, c.dir, c.suffix),
			Kind:     c.kind,
			Evidence: ev,
		})
	}
	return out
}

// Plan is the reviewable uninstall plan.
type Plan struct {
	App         App        `json:"app"`
	Refusal     string     `json:"refusal,omitempty"` // reason for refusal (running, system...)
	BundleBytes int64      `json:"bundle_bytes"`
	Leftovers   []Leftover `json:"leftovers"`
	// WithData: when true, leftovers are also included in the removal.
	WithData bool `json:"with_data"`
}

// PlanUninstall builds the plan for a bundle ID.
func PlanUninstall(bundleID string, withData bool) (*Plan, error) {
	apps := ListApps()
	for _, a := range apps {
		if a.BundleID == bundleID {
			// same path as the batch: the sibling guard applies to EVERY --with-data
			return PlanMultiOfApps(apps, []string{bundleID}, withData).Plans[0], nil
		}
	}
	return nil, fmt.Errorf("%w: bundle ID %q is not in %s", ErrAppNotFound, bundleID, strings.Join(AppsRoots, ", "))
}

// planForApp builds the plan from an already-listed App (without rescanning).
func planForApp(a App, withData bool) *Plan {
	p := &Plan{App: a, BundleBytes: a.Size, WithData: withData}
	if a.Running {
		p.Refusal = "app (or a process inside it) is running, or could not be verified — quit it before uninstalling"
	}
	if !strings.HasSuffix(a.Path, ".app") || !underAppsRoot(a.Path) {
		p.Refusal = "bundle outside the known app roots"
	}
	if !safeComponent(a.BundleID) || !safeComponent(a.Name) {
		p.Refusal = fmt.Sprintf("bundle ID %q or name %q is not a safe file name (empty, \"..\" or containing \"/\") — remove the app manually via Finder", a.BundleID, a.Name)
	}
	p.Leftovers = candidatesFor(a)
	return p
}

// underAppsRoot: the bundle is a DIRECT child of an app root (the same
// shape ListApps produces), at an already-clean path (no ".." in the middle).
func underAppsRoot(path string) bool {
	if path != filepath.Clean(path) {
		return false
	}
	for _, root := range AppsRoots {
		if filepath.Dir(path) == expand(root) {
			return true
		}
	}
	return false
}

// validateForExecute revalidates the plan at the action boundary: Plan is
// public (library) and can be built by hand — the funnel decides, not
// whoever built it (ADR-014/015). Bundle = direct child of AppsRoots, with
// the bundle ID and name the plan claims, and not running right now; each
// leftover = one of the app's own exact-evidence paths. Refuses before
// moving anything.
func validateForExecute(p *Plan) error {
	if !strings.HasSuffix(p.App.Path, ".app") || !underAppsRoot(p.App.Path) {
		return fmt.Errorf("bundle %q outside the known app roots", p.App.Path)
	}
	// The plan is a stale snapshot: the app may have been opened during the
	// picker or the confirmation prompt. Read the bundle's executable NOW
	// (not the plan's) and the process list NOW.
	bundleID, executable, err := readInfoPlist(p.App.Path)
	if err != nil {
		return fmt.Errorf("bundle %q has no readable evidence: %w", p.App.Path, err)
	}
	// Leftovers are derived from the plan's BundleID/Name: they must be the
	// on-disk bundle's, otherwise a forged plan takes another app's data.
	if bundleID != p.App.BundleID || strings.TrimSuffix(filepath.Base(p.App.Path), ".app") != p.App.Name {
		return fmt.Errorf("plan does not match the bundle on disk (%q, %q)", bundleID, filepath.Base(p.App.Path))
	}
	if takeSnapshot().running(p.App.Path, executable) {
		return fmt.Errorf("%s started running after the plan was made — quit it before uninstalling", p.App.Name)
	}
	if !p.WithData {
		return nil
	}
	allowed := map[string]bool{}
	for _, c := range candidatePaths(p.App) {
		allowed[c.Path] = true
	}
	for _, lo := range p.Leftovers {
		if !allowed[lo.Path] {
			return fmt.Errorf("leftover %q is not exact evidence of %q", lo.Path, p.App.BundleID)
		}
	}
	return nil
}

// Execute moves the bundle and (if WithData) the leftovers to the Trash.
// Everything is reversible; every action is logged.
func Execute(p *Plan, dryRun bool, log *core.OpLog) (int64, error) {
	refusal := p.Refusal
	if refusal == "" {
		if err := validateForExecute(p); err != nil {
			refusal = "revalidation: " + err.Error()
		}
	}
	if refusal != "" {
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: p.App.Path, Reason: "refused: " + refusal})
		}
		return 0, fmt.Errorf("uninstall refused: %s", refusal)
	}
	var total int64
	if dryRun {
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeDryRun, Action: "removed", Path: p.App.Path, Bytes: p.BundleBytes})
		}
		return p.BundleBytes, nil
	}
	if _, err := core.MoveToTrash(p.App.Path); err != nil {
		return 0, fmt.Errorf("bundle to Trash: %w", err)
	}
	total += p.BundleBytes
	if log != nil {
		log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: p.App.Path, Bytes: p.BundleBytes})
	}
	if p.WithData {
		for _, lo := range p.Leftovers {
			if _, err := core.MoveToTrash(lo.Path); err != nil {
				return total, fmt.Errorf("leftover %s: %w", lo.Path, err)
			}
			total += lo.Size
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: lo.Path, Bytes: lo.Size, Reason: "leftover:" + lo.Evidence})
			}
		}
	}
	return total, nil
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// maxParallel limits the measurement workers: available CPUs, capped at 12
// (the walk is metadata I/O; more than that doesn't help and loads the system).
func maxParallel() int {
	n := runtime.NumCPU()
	if n > 12 {
		return 12
	}
	if n < 2 {
		return 2
	}
	return n
}
