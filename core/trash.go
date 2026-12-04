package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// homeDir honours $HOME (os.UserHomeDir), which enables hermetic tests.
func homeDir() (string, error) {
	return os.UserHomeDir()
}

// TrashPath returns the path of the user's Trash ($HOME/.Trash).
func TrashPath() (string, error) {
	return TrashPathIn("")
}

// TrashPathIn is TrashPath with an injected home ("" = $HOME).
func TrashPathIn(homeOpt string) (string, error) {
	return filepath.Join(homeOrEnv(homeOpt), ".Trash"), nil
}

// MoveToTrash moves path to the Trash, using a unique name on collision.
// Accepts ~ and resolves symlinks. Returns the final destination in the Trash.
func MoveToTrash(path string) (string, error) {
	return MoveToTrashIn("", path)
}

// MoveToTrashIn is MoveToTrash with an injected home ("" = $HOME) — the
// Trash is always the one of the given home, never the process's.
func MoveToTrashIn(homeOpt, path string) (string, error) {
	trash, err := TrashPathIn(homeOpt)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", err
	}
	abs := expandIn(homeOpt, path)
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	base := filepath.Base(abs)
	for i := 0; i < maxTrashNameTries; i++ {
		dst := filepath.Join(trash, trashName(base, i))
		var err error
		if info.IsDir() {
			err = renameDirNoClobber(abs, dst)
		} else {
			err = renameFileNoClobber(abs, dst)
		}
		if err == nil {
			return dst, nil
		}
		if !errors.Is(err, errTrashNameTaken) {
			return "", err
		}
	}
	return "", fmt.Errorf("trash: no free name for %q after %d attempts", base, maxTrashNameTries)
}

// maxTrashNameTries bounds the search for a free name in the Trash.
const maxTrashNameTries = 1000

var errTrashNameTaken = errors.New("name already taken in the Trash")

// trashName generates the i-th candidate: base, "stem HH-MM-SS.mmm.ext",
// "stem HH-MM-SS.mmm N.ext"… Leftovers with the same basename (Caches/<id>,
// WebKit/<id>…) are moved in the same millisecond; the timestamp alone
// collided — a directory failed mid-batch, a file OVERWROTE the previous
// item already in the Trash.
func trashName(base string, i int) string {
	if i == 0 {
		return base
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stamp := time.Now().Format("15-04-05.000")
	if i == 1 {
		return fmt.Sprintf("%s %s%s", stem, stamp, ext)
	}
	return fmt.Sprintf("%s %s %d%s", stem, stamp, i, ext)
}

// renameFileNoClobber: rename(2) of a file OVERWRITES the destination, so
// the name is reserved atomically with an O_EXCL placeholder and the rename
// only replaces that empty placeholder, never an item already in the Trash.
func renameFileNoClobber(src, dst string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if os.IsExist(err) {
		return errTrashNameTaken
	}
	if err != nil {
		return err
	}
	f.Close()
	if err := os.Rename(src, dst); err != nil {
		os.Remove(dst) // only the empty placeholder created above
		return err
	}
	return nil
}

// renameDirNoClobber: rename(2) of a directory does not overwrite content
// (non-empty destination → ENOTEMPTY/EEXIST, file → ENOTDIR). A failure with
// the destination existing = name taken, try the next one.
func renameDirNoClobber(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if _, lerr := os.Lstat(dst); lerr == nil {
		return errTrashNameTaken
	}
	return err
}
