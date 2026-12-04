// Package purge finds rebuildable project artifacts (node_modules,
// target, dist…) with an age rule. Protections (ADR-011/017): an artifact with a
// nested .git, a deploy key, a file tracked in the parent repo or an unverifiable
// age is NEVER a candidate. Age = most recent activity inside the artifact (scan.Entry.ModTime).
package purge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
	"github.com/caduxl007/tatu/ui"
)

// DefaultRoots are the project roots scanned when there is no config.
var DefaultRoots = []string{
	"~/Projects", "~/GitHub", "~/dev", "~/src", "~/code", "~/www",
}

// Artifacts are the directory names searched for during discovery.
// "build" and "dist" are allowed ONLY with the .git/key protections,
// because in theory they may contain authored files. The funnel
// (core.PurgeRemove) only deletes the names in core.PurgeArtifactNames —
// adding names here changes what shows up, not what can be deleted.
var Artifacts = core.PurgeArtifactNames()

// KeyPatterns: a file with one of these names inside the artifact = protected.
var KeyPatterns = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "id_x25519"}

// ConfigPath is the custom roots file (one path per line).
// Present and readable = replaces DefaultRoots. Present and unreadable = error
// (fail-closed, same rule as the whitelist).
func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tatu", "purge_roots")
}

// Roots resolves the active roots.
func Roots() ([]string, error) {
	data, err := os.ReadFile(ConfigPath())
	if os.IsNotExist(err) {
		return DefaultRoots, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRootsUnreadable, err)
	}
	var roots []string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		roots = append(roots, line)
	}
	if len(roots) == 0 {
		return DefaultRoots, nil
	}
	if err := validateRoots(roots); err != nil {
		return nil, err
	}
	return roots, nil
}

// ErrRootsUnreadable is the sentinel for a purge_roots that exists but is unreadable
// (fail-closed: purge aborts instead of scanning the default roots).
var ErrRootsUnreadable = errors.New("purge roots unreadable")

// ErrUnsafeRoot is the sentinel for a root that is too broad (~, /, an ancestor of
// home, ~/Library, relative): purge aborts entirely (ADR-016).
var ErrUnsafeRoot = errors.New("unsafe purge root")

// validateRoots refuses the whole set if ANY root is unsafe — one bad
// line doesn't turn into "scan the rest" (same rule as the whitelist).
func validateRoots(roots []string) error {
	for _, r := range roots {
		if err := core.ValidatePurgeRoot(r); err != nil {
			return fmt.Errorf("%w: %v — use project folders (e.g. ~/www)", ErrUnsafeRoot, err)
		}
	}
	return nil
}

// keyExtensions: private key/certificate with key (lowercase; the name is
// compared case-insensitively). Any of them inside the artifact = protected.
var keyExtensions = []string{".pem", ".key", ".pfx", ".p12", ".jks", ".keystore", ".ppk", ".p8", ".mobileprovision"}

// Artifact is a candidate found.
type Artifact struct {
	Project  string        `json:"project"` // project root (~/…)
	Name     string        `json:"name"`    // node_modules, target…
	Path     string        `json:"path"`
	Size     int64         `json:"size"`
	Files    int64         `json:"files"`
	Idle     time.Duration `json:"idle"`
	Eligible bool          `json:"eligible"`
	Reason   string        `json:"reason,omitempty"` // why it is not eligible
}

// Discover scans the configured roots (up to maxDepth levels)
// looking for artifacts. onProject is called when each root finishes.
// Cancellable via context (honest partial result).
func Discover(ctx context.Context, olderThan time.Duration, onProject func(root string, found int)) ([]Artifact, error) {
	roots, err := Roots()
	if err != nil {
		return nil, err
	}
	return DiscoverRoots(ctx, roots, olderThan, onProject)
}

// DiscoverRoots is Discover with injected roots (library embedders).
func DiscoverRoots(ctx context.Context, roots []string, olderThan time.Duration, onProject func(root string, found int)) ([]Artifact, error) {
	if err := validateRoots(roots); err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-olderThan)
	var out []Artifact
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		r := expand(root)
		if _, err := os.Stat(r); err != nil {
			if onProject != nil {
				onProject(root, 0)
			}
			continue
		}
		found := 0
		walkArtifacts(ctx, r, maxDepth, func(dir string) {
			found++
			out = append(out, inspectArtifact(dir, cutoff))
		})
		if onProject != nil {
			onProject(root, found)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

const maxDepth = 6

// walkArtifacts descends up to maxDepth looking for directories named like
// an artifact; on finding one, it does NOT descend into it (it is the whole target).
func walkArtifacts(ctx context.Context, dir string, depth int, fn func(string)) {
	if depth <= 0 || ctx.Err() != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") && !isArtifact(e.Name()) {
			continue
		}
		if isArtifact(e.Name()) {
			fn(filepath.Join(dir, e.Name()))
			continue // does not descend into the artifact
		}
		walkArtifacts(ctx, filepath.Join(dir, e.Name()), depth-1, fn)
	}
}

func isArtifact(name string) bool {
	for _, a := range Artifacts {
		if name == a {
			return true
		}
	}
	return false
}

func inspectArtifact(dir string, cutoff time.Time) Artifact {
	a := Artifact{
		Project: ui.TrimHome(filepath.Dir(dir)),
		Name:    filepath.Base(dir),
		Path:    dir,
	}
	// Protections first (even without measuring size). .git can be a
	// directory OR a file (worktree/submodule) — both count as a repo.
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		a.Reason = "contains .git (nested repo or worktree)"
		return a
	}
	if reason := hasKeyMaterial(dir); reason != "" {
		a.Reason = reason
		return a
	}
	if reason := missingProjectMarker(dir); reason != "" {
		a.Reason = reason
		return a
	}
	if reason := gitTracked(dir); reason != "" {
		a.Reason = reason
		return a
	}
	e := scan.Dir(dir)
	a.Size, a.Files = e.Size, e.Files
	if e.ModTime.IsZero() {
		a.Reason = "age unverifiable"
		return a
	}
	if e.Partial {
		a.Reason = "age unverifiable (unreadable subfolders)"
		return a
	}
	a.Idle = time.Since(e.ModTime)
	if !e.ModTime.Before(cutoff) {
		a.Reason = "active (younger than threshold)"
		return a
	}
	a.Eligible = true
	return a
}

// hasKeyMaterial looks for deploy keys at the artifact root AND in the
// immediate sublevel (shallow, cheap pattern — what the documentation promises).
func hasKeyMaterial(dir string) string {
	if reason := keyFilesIn(dir); reason != "" {
		return reason
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if reason := keyFilesIn(filepath.Join(dir, e.Name())); reason != "" {
			return reason
		}
	}
	return ""
}

func keyFilesIn(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := strings.ToLower(e.Name()) // ID_RSA, server.PEM count too
		for _, k := range KeyPatterns {
			// id_ed25519, id_ed25519.pub, id_ed25519_sk, id_rsa-cert.pub…
			if n == k || strings.HasPrefix(n, k+".") || strings.HasPrefix(n, k+"_") || strings.HasPrefix(n, k+"-") {
				return "contains deployment key: " + e.Name()
			}
		}
		for _, ext := range keyExtensions {
			if strings.HasSuffix(n, ext) {
				return "contains key material: " + e.Name()
			}
		}
	}
	return ""
}

// gitTimeout bounds each git query (huge/stuck repo = protected).
const gitTimeout = 10 * time.Second

// gitTracked protects an artifact with a TRACKED file in the repo that contains it
// (committed dist/, committed vendor/): it is repo content, not rebuildable
// junk (ADR-017). No repo above → "". Git unavailable, erroring
// or slow → protected (it cannot be proven safe).
func gitTracked(dir string) string {
	parent := filepath.Dir(dir)
	if !insideGitRepo(parent) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	// -t tags each file: "H " tracked, "? " new and NOT ignored
	// (uncommitted work). Ignored by the project = build output.
	args := append(append([]string{}, gitHardening...), "-C", parent,
		"ls-files", "-z", "-t", "--cached", "--others", "--exclude-standard", "--", filepath.Base(dir))
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = gitEnv(os.Environ())
	cmd.WaitDelay = time.Second // don't wait for a grandchild holding the pipe past the timeout
	out, err := cmd.Output()
	if err != nil {
		return fmt.Sprintf("git tracking unverifiable (%v)", err)
	}
	untracked := false
	for _, entry := range strings.Split(string(out), "\x00") {
		switch {
		case strings.HasPrefix(entry, "? "):
			untracked = true
		case entry != "":
			return "contains files tracked by git in the parent repo"
		}
	}
	if untracked {
		return "contains untracked files not ignored by the repo (uncommitted work)"
	}
	return ""
}

// projectMarkers: GENERIC names are only artifacts with the tool's project
// file next to them — otherwise `internal/build` (Go code), a book's `dist`,
// or an authored `vendor` would be deleted forever (ADR-026).
// node_modules/.next/.turbo are tool-specific and don't need one.
var projectMarkers = map[string][]string{
	"build":  {"package.json", "build.gradle", "build.gradle.kts", "settings.gradle", "CMakeLists.txt", "pyproject.toml", "setup.py", "Makefile", "pubspec.yaml"},
	"dist":   {"package.json", "pyproject.toml", "setup.py", "Cargo.toml"},
	"target": {"Cargo.toml", "pom.xml", "build.sbt", "project.clj"},
	"vendor": {"go.mod", "composer.json", "Gemfile"},
	".build": {"Package.swift"},
}

func missingProjectMarker(dir string) string {
	markers, generic := projectMarkers[filepath.Base(dir)]
	if !generic {
		return ""
	}
	parent := filepath.Dir(dir)
	for _, m := range markers {
		if _, err := os.Stat(filepath.Join(parent, m)); err == nil {
			return ""
		}
	}
	return "no project file next to it (" + strings.Join(markers, ", ") + ")"
}

// gitHardening: the analyzed repo is NOT trusted (zip/tarball with .git/
// in a purge root). Command-line config overrides the repo's:
// no repo-configured command runs, nothing is written (ADR-019).
var gitHardening = []string{
	"--no-optional-locks",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.untrackedCache=false",
}

// gitEnv removes every inherited GIT_* (GIT_DIR/GIT_WORK_TREE from a hook or
// IDE would point ls-files at another repo) and ignores system and
// global config — only the repo and the flags above decide.
func gitEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+4)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
	)
}

// insideGitRepo looks for .git (a directory or a worktree/submodule file)
// from dir upward.
func insideGitRepo(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// Execute permanently deletes the eligible artifacts, via core.PurgeRemove
// (funnel + oplog), against the active roots (Roots). Protected and active ones are
// skipped with a reason (never deleted). At the deletion boundary the protections
// and the age are RE-checked: whatever changed between preview and execution is
// decided by the current state. Whoever discovered with DiscoverRoots uses
// ExecuteRoots with the same roots.
func Execute(arts []Artifact, olderThan time.Duration, log *core.OpLog) int64 {
	roots, err := Roots()
	if err != nil {
		for _, a := range arts {
			logSkip(log, a, err.Error())
		}
		return 0
	}
	return ExecuteRoots(arts, roots, olderThan, log)
}

// ExecuteRoots is Execute with injected roots. Artifact is public (library):
// outside the roots, a name that is not an artifact, a symlink etc. are refused and
// recorded in the oplog — never swallowed.
func ExecuteRoots(arts []Artifact, roots []string, olderThan time.Duration, log *core.OpLog) int64 {
	if err := validateRoots(roots); err != nil {
		for _, a := range arts {
			logSkip(log, a, err.Error())
		}
		return 0
	}
	var total int64
	for _, a := range arts {
		if !a.Eligible {
			continue
		}
		if !underRoots(a.Path, roots) {
			logSkip(log, a, "outside the purge roots")
			continue
		}
		re := inspectArtifact(a.Path, time.Now().Add(-olderThan))
		if !re.Eligible {
			logSkip(log, a, "not eligible now: "+re.Reason)
			continue // became protected or active since the preview: stays
		}
		if err := core.PurgeRemove(a.Path, a.Size, log); err != nil {
			if !errors.Is(err, core.ErrPartialRemoval) { // partial removal was already recorded
				logSkip(log, a, err.Error())
			}
			continue
		}
		total += a.Size
	}
	return total
}

// underRoots: a canonical path strictly under some root.
func underRoots(path string, roots []string) bool {
	if path != filepath.Clean(path) {
		return false
	}
	for _, root := range roots {
		r := filepath.Clean(expand(root))
		if strings.HasPrefix(path, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func logSkip(log *core.OpLog, a Artifact, reason string) {
	if log == nil {
		return
	}
	log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: a.Path, Bytes: a.Size, Reason: "refused: " + reason})
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}
