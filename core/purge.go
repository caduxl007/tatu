package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrPartialRemoval: removal started and stopped midway (part already deleted).
// The oplog gets a "partial" record — never "kept".
var ErrPartialRemoval = errors.New("partial removal")

// purgeArtifactNames are the ONLY directory names the purge funnel accepts
// to delete. They live in core (not in purge.Artifacts, which is a public
// discovery var): an embedder that adds "src" to discovery is still
// blocked here (ADR-016).
var purgeArtifactNames = []string{"node_modules", "target", "dist", "build", ".build", ".next", ".turbo", "vendor"}

// PurgeArtifactNames returns a copy of the names the funnel accepts.
func PurgeArtifactNames() []string {
	return append([]string(nil), purgeArtifactNames...)
}

// IsPurgeArtifactName reports whether name is an artifact the funnel accepts.
func IsPurgeArtifactName(name string) bool {
	for _, a := range purgeArtifactNames {
		if name == a {
			return true
		}
	}
	return false
}

// PurgeRemove permanently deletes a rebuildable project artifact
// (node_modules, target…). Outside AllowedCleanRoots BY DESIGN (ADR-011):
// purge is a separate surface, guarded by age, protections (nested .git,
// deploy keys) and an explicit --yes — not by a cache allowlist. But the
// funnel decides on its own what is NEVER an artifact (ADR-016).
// Like every deletion, it goes through core and leaves an oplog.
func PurgeRemove(path string, size int64, log *OpLog) error {
	if err := validatePurgePath(path); err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		if _, statErr := os.Lstat(path); statErr == nil {
			// deleted part and stopped: record the truth (rule 9)
			if log != nil {
				log.Append(OpRecord{Mode: ModePermanent, Action: "partial", Path: path,
					Reason: "purge:artifact incomplete: " + err.Error()})
			}
			return fmt.Errorf("%w: %s: %v", ErrPartialRemoval, path, err)
		}
		return err
	}
	if log != nil {
		log.Append(OpRecord{
			Mode:   ModePermanent,
			Action: "removed",
			Path:   path,
			Bytes:  size,
			Reason: "purge:artifact",
		})
	}
	return nil
}

// validatePurgePath: absolute and canonical path, artifact name, REAL
// directory (a symlink named like an artifact is neither followed nor
// deleted) and outside the areas that never hold project artifacts.
func validatePurgePath(path string) error {
	if !filepath.IsAbs(path) || path != filepath.Clean(path) {
		return fmt.Errorf("purge: %q is not a canonical absolute path", path)
	}
	if !IsPurgeArtifactName(filepath.Base(path)) {
		return fmt.Errorf("purge: %q is not a rebuildable artifact (%s)", path, strings.Join(purgeArtifactNames, ", "))
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("purge: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("purge: %q is not a real directory (symlinks are not followed)", path)
	}
	// Where the artifact REALLY is: parent with symlinks resolved.
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("purge: %w", err)
	}
	return checkPurgeArea(filepath.Join(parent, filepath.Base(path)))
}

// ValidatePurgeRoot refuses purge roots that are too broad: the walk
// descends up to 6 levels and finding build/dist/vendor in ~/Library or
// ~/Documents means PERMANENTLY deleting app/user data. Accepts ~.
func ValidatePurgeRoot(root string) error {
	abs := expandIn("", root)
	if root == "" || !filepath.IsAbs(abs) {
		return fmt.Errorf("root %q: use an absolute path or one starting with ~", root)
	}
	resolved := resolve(filepath.Clean(abs))
	if err := checkPurgeArea(resolved); err != nil {
		return err
	}
	// The standard macOS folders THEMSELVES hold authored data (a "build" or
	// "dist" in ~/Documents is the user's work). A subfolder of them, such as
	// ~/Documents/code, is an explicit choice and is valid.
	home := resolve("~")
	for _, std := range userFolders {
		p := filepath.Join(home, std)
		if PathWithin(resolved, p) && PathWithin(p, resolved) {
			return fmt.Errorf("root %q is the entire ~/%s folder — use the projects subfolder (e.g. ~/%s/code)", root, std, std)
		}
	}
	return nil
}

// userFolders: the user's standard folders, which are never a purge root as a whole.
var userFolders = []string{"Documents", "Desktop", "Downloads", "Pictures", "Movies", "Music", "Public", "Applications"}

// checkPurgeArea (already-resolved path): never "/", a protected prefix,
// the home itself or an ancestor of it, nor anything under ~/Library.
// No determinable HOME → refuse (fail-closed).
func checkPurgeArea(resolved string) error {
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(strings.ToLower(resolved), strings.ToLower(p)) {
			return fmt.Errorf("%q is under protected root %s", resolved, p)
		}
	}
	if _, err := SafeHome(""); err != nil {
		return fmt.Errorf("purge refused: %w", err)
	}
	home := resolve("~")
	if PathWithin(home, resolved) {
		return fmt.Errorf("%q is the home or an ancestor of it", resolved)
	}
	if PathWithin(resolved, filepath.Join(home, "Library")) {
		return fmt.Errorf("%q is under ~/Library (app data, never a project)", resolved)
	}
	// Allowlist (ADR-025): projects live in home or on an external volume
	// (/Volumes/<volume>/<folder>). /Applications, /opt/homebrew, /usr/local,
	// /Users/Shared… never.
	underVolume := false
	if rest, ok := strings.CutPrefix(strings.ToLower(resolved), "/volumes/"); ok {
		underVolume = strings.Contains(strings.Trim(rest, "/"), "/")
	}
	if !PathWithin(resolved, home) && !underVolume {
		return fmt.Errorf("%q is outside home and external volumes (/Volumes/<volume>/<folder>)", resolved)
	}
	// Inside an .app bundle it is app code (Electron's node_modules).
	for _, part := range strings.Split(resolved, string(filepath.Separator)) {
		if strings.HasSuffix(strings.ToLower(part), ".app") {
			return fmt.Errorf("%q is inside an app (%s)", resolved, part)
		}
	}
	return nil
}

// RemoveCleanPathIn deletes a child of a cleanup target AFTER
// revalidating against the allowlist. It is the only path through which
// cache-content cleanup may call RemoveAll — the funnel (ADR-014).
func RemoveCleanPathIn(homeOpt, path string) error {
	abs, err := funnelPath(homeOpt, path)
	if err != nil {
		return err
	}
	return os.RemoveAll(abs) // exactly what was validated
}

// funnelPath expands ~, requires an absolute path and validates — the
// funnel acts on THAT string (validating the expanded one and deleting the
// raw one used to delete ./~/Library/... relative to the cwd).
func funnelPath(homeOpt, path string) (string, error) {
	abs := filepath.Clean(expandIn(homeOpt, path))
	if !filepath.IsAbs(abs) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrProtectedPath, path)
	}
	if err := ValidateCleanPathIn(homeOpt, abs); err != nil {
		return "", err
	}
	if err := refuseOwnLog(homeOpt, abs); err != nil {
		return "", err
	}
	return abs, nil
}

// TrashCleanPathIn moves a child of a cleanup target to the Trash AFTER
// revalidating against the allowlist — the counterpart of RemoveCleanPathIn
// for targets with Trash: true.
func TrashCleanPathIn(homeOpt, path string) (string, error) {
	abs, err := funnelPath(homeOpt, path)
	if err != nil {
		return "", err
	}
	return MoveToTrashIn(homeOpt, abs)
}

// refuseOwnLog: the funnel never deletes the operations.log directory nor
// an ancestor of it — deleting the audit trail is the opposite of what it
// exists to guarantee (ADR-027).
func refuseOwnLog(homeOpt, path string) error {
	resolved := resolveIn(homeOpt, path)
	logDir := resolveIn(homeOpt, OpLogDir(homeOpt))
	if PathWithin(resolved, logDir) || PathWithin(logDir, resolved) {
		return fmt.Errorf("%w: %s contains the tatu operations.log", ErrProtectedPath, path)
	}
	return nil
}

// RemoveCleanPath is RemoveCleanPathIn against the process $HOME.
func RemoveCleanPath(path string) error {
	return RemoveCleanPathIn("", path)
}
