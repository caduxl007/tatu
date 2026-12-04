package clean

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/caduxl007/tatu/core"
)

// Whitelist is the list of paths protected by the user
// (~/.config/tatu/whitelist, one path per line, # starts a comment).
//
// Fail-closed contract: missing file = empty list; existing but
// unreadable file = ERROR, and cleanup stops. It never proceeds without the whitelist.
type Whitelist struct {
	// home against which entries with ~ resolve (injection for the lib;
	// empty = the process $HOME).
	home string
	// Entries are the protected paths, as written in the file.
	Entries []string `json:"entries"`
}

// WhitelistPath returns the path of the whitelist file.
func WhitelistPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".config/tatu/whitelist"
	}
	return filepath.Join(home, ".config", "tatu", "whitelist")
}

// LoadWhitelist loads the whitelist from disk (the user's default path).
//   - file does not exist: returns an empty list, no error
//   - file exists but is unreadable or has an invalid line: error (fail-closed),
//     always wrapping the ErrWhitelistUnreadable sentinel
func LoadWhitelist() (Whitelist, error) {
	return loadWhitelistAt(WhitelistPath(), "")
}

// loadWhitelistAt is LoadWhitelist with an injected path and home (lib).
func loadWhitelistAt(path, home string) (Whitelist, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// Truly missing = empty list. But a broken symlink (dotfiles whose
		// target changed, an iCloud file not downloaded) EXISTS: the user has
		// a whitelist we cannot read — fail-closed.
		if _, lerr := os.Lstat(path); lerr == nil {
			return Whitelist{home: home}, fmt.Errorf("%w: %s exists but points to something that does not exist: cleanup aborted (fail-closed)", ErrWhitelistUnreadable, path)
		}
		return Whitelist{home: home}, nil
	}
	if err != nil {
		return Whitelist{home: home}, fmt.Errorf("%w: %s exists but could not be read (%v): cleanup aborted (fail-closed)", ErrWhitelistUnreadable, path, err)
	}
	wl := Whitelist{home: home}
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "\t") {
			return Whitelist{home: home}, fmt.Errorf("%w: line %d: tab is not a separator — one path per line (%q)", ErrWhitelistUnreadable, i+1, line)
		}
		if !filepath.IsAbs(line) && !strings.HasPrefix(line, "~") {
			return Whitelist{home: home}, fmt.Errorf("%w: line %d: use an absolute path or one starting with ~ (%q)", ErrWhitelistUnreadable, i+1, line)
		}
		wl.Entries = append(wl.Entries, line)
	}
	return wl, nil
}

// Matches reports whether path conflicts with any whitelist entry.
// Conflict = overlap in resolved space (symlinks resolved): the target is
// under the entry, or the entry is under the target.
// When in doubt, it protects — never the opposite.
func (wl Whitelist) Matches(path string) bool {
	if len(wl.Entries) == 0 {
		return false
	}
	home := wl.home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	abs := resolvePathIn(home, path)
	for _, entry := range wl.Entries {
		e := resolvePathIn(home, entry)
		// overlap in both directions, case-insensitive and by file identity:
		// `~/Library/Caches/yarn` protects the real `Yarn` folder
		if core.PathWithin(abs, e) || core.PathWithin(e, abs) {
			return true
		}
	}
	return false
}

func resolvePathIn(home, p string) string {
	if strings.HasPrefix(p, "~") {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	// nearest existing ancestor
	dir, base := filepath.Split(abs)
	if r, err := filepath.EvalSymlinks(filepath.Clean(dir)); err == nil {
		return filepath.Join(r, base)
	}
	return abs
}
