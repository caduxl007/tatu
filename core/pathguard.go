package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProtectedPrefixes are roots the lib never touches, not even with sudo.
// They mirror the areas macOS protects with SIP.
var ProtectedPrefixes = []string{
	"/System",
	"/Library/Apple",
	"/private/var/db/powerlog", // live telemetry DBs
	"/Library/Updates",         // Software Update staging
	"/macOS Install Data",
}

// AllowedCleanRoots are the only roots under which cleanup targets may
// live. A target outside them is refused (fail-closed).
// ~/Library/pnpm and ~/Library/Developer/Xcode were added by ADR-009
// (the pnpm store and Xcode build artifacts are rebuildable; Archives
// and user data under the same root never become targets).
var AllowedCleanRoots = []string{
	"~/Library/Caches",
	"~/Library/Logs",
	"~/Library/Application Support",
	"~/Library/Containers",
	"~/Library/Group Containers",
	"~/Library/WebKit",
	"~/Library/Saved Application State",
	"~/Library/pnpm",
	"~/Library/Developer/Xcode",
}

var ErrProtectedPath = errors.New("path is protected or outside allowed roots")

// ErrUnsafeHome: HOME missing, relative, "/" or nonexistent. Every allowed
// root is relative to home — with HOME="/" the allowlist would become the
// system's /Library/*. Fail-closed.
var ErrUnsafeHome = errors.New("unsafe or missing HOME")

// SafeHome returns the effective home (injected or $HOME) if it is an
// existing absolute directory and not the root; otherwise ErrUnsafeHome.
func SafeHome(homeOpt string) (string, error) {
	home := homeOrEnv(homeOpt)
	if home == "" || !filepath.IsAbs(home) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrUnsafeHome, home)
	}
	home = filepath.Clean(home)
	if home == string(filepath.Separator) {
		return "", fmt.Errorf("%w: home is the disk root", ErrUnsafeHome)
	}
	fi, err := os.Stat(home)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%w: %q is not an existing directory", ErrUnsafeHome, home)
	}
	if r, err := filepath.EvalSymlinks(home); err != nil || r == string(filepath.Separator) {
		return "", fmt.Errorf("%w: %q resolves to the root or does not resolve", ErrUnsafeHome, home)
	}
	return home, nil
}

// expandIn resolves ~ against the injected home ("" = the process $HOME).
func expandIn(homeOpt, p string) string {
	if strings.HasPrefix(p, "~") {
		return filepath.Join(homeOrEnv(homeOpt), strings.TrimPrefix(p, "~"))
	}
	return p
}

// homeOrEnv returns the injected home or the environment one.
func homeOrEnv(homeOpt string) string {
	if homeOpt != "" {
		return homeOpt
	}
	home, _ := homeDir()
	return home
}

// resolve applies EvalSymlinks + Abs; for nonexistent paths, it resolves
// the nearest existing ancestor and re-appends the rest — without this, a
// not-yet-created target under /var falls outside the /private/var prefix.
func resolve(p string) string {
	return resolveIn("", p)
}

func resolveIn(homeOpt, p string) string {
	abs := expandIn(homeOpt, p)
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	} else {
		// Walk up to the nearest existing ancestor, resolve it and re-append.
		var suffix []string
		dir, base := filepath.Split(abs)
		if base != "" {
			suffix = append(suffix, base)
		}
		d := filepath.Clean(dir)
		for {
			if r2, err2 := filepath.EvalSymlinks(d); err2 == nil {
				for i := len(suffix) - 1; i >= 0; i-- {
					r2 = filepath.Join(r2, suffix[i])
				}
				abs = r2
				break
			}
			if d == string(filepath.Separator) || d == "." {
				break
			}
			parent, name := filepath.Split(d)
			if name == "" {
				break
			}
			suffix = append(suffix, name)
			d = filepath.Clean(parent)
		}
	}
	if a, err := filepath.Abs(abs); err == nil {
		abs = a
	}
	return abs
}

// rootIsReal: no component between home and the allowed root is a symlink
// (Lstat at each level: Library, Library/Logs…).
func rootIsReal(homeOpt, root string) bool {
	home := filepath.Clean(homeOrEnv(homeOpt))
	rel, err := filepath.Rel(home, filepath.Clean(expandIn(homeOpt, root)))
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	cur := home
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return true // does not exist yet: nothing to widen
		}
		if err != nil {
			return false
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// ValidateCleanPath validates that path is a legitimate cleanup target
// (against the process $HOME). Embedders use ValidateCleanPathIn.
func ValidateCleanPath(path string) error {
	return ValidateCleanPathIn("", path)
}

// ValidateCleanPathIn is ValidateCleanPath with an injected home ("" = $HOME).
func ValidateCleanPathIn(homeOpt, path string) error {
	if _, err := SafeHome(homeOpt); err != nil {
		return fmt.Errorf("%w (%v)", ErrProtectedPath, err)
	}
	resolved := resolveIn(homeOpt, path)
	if resolved == "" {
		return ErrProtectedPath
	}
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(resolved, p) {
			return ErrProtectedPath
		}
	}
	// home also in resolved space (symlinks): /var vs /private/var
	home := resolveIn(homeOpt, "~")
	for _, root := range AllowedCleanRoots {
		r := resolveIn(homeOpt, root)
		if resolved == r || strings.HasPrefix(resolved, r+string(filepath.Separator)) {
			// a root (or ~/Library in the path) that is a symlink widens the allowlist:
			// ~/Library/Logs -> ~ would make user-logs clean the entire home
			if !rootIsReal(homeOpt, root) {
				return fmt.Errorf("%w: root %s is (or passes through) a symlink", ErrProtectedPath, root)
			}
			if resolved != home && !strings.HasPrefix(resolved, home+string(filepath.Separator)) {
				return ErrProtectedPath
			}
			return nil
		}
	}
	return ErrProtectedPath
}

// PathWithin reports whether p is dir or lies under dir (already-resolved
// paths). APFS is case-insensitive: `~/library` IS `~/Library`. It compares
// case-insensitively (the conservative side: on a case-sensitive volume it
// at most protects too much) and, for what exists on disk, also by file
// identity (os.SameFile) — covering Unicode normalization and spellings the
// string comparison misses. Basis of every area/overlap check that PROTECTS
// something.
func PathWithin(p, dir string) bool {
	if withinFold(p, dir) {
		return true
	}
	di, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for q := p; ; {
		if qi, err := os.Stat(q); err == nil && os.SameFile(qi, di) {
			return true
		}
		parent := filepath.Dir(q)
		if parent == q {
			return false
		}
		q = parent
	}
}

func withinFold(p, dir string) bool {
	dir = strings.TrimSuffix(dir, string(filepath.Separator))
	if len(p) < len(dir) || !strings.EqualFold(p[:len(dir)], dir) {
		return false
	}
	return len(p) == len(dir) || p[len(dir)] == filepath.Separator
}
