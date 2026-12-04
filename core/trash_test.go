package core

import (
	"os"
	"path/filepath"
	"testing"
)

// An app's leftovers usually have the SAME basename (Caches/<id>,
// WebKit/<id>, Containers/<id>…) and are moved in the same millisecond.
// Each needs its own destination in the Trash: neither an error midway
// through the batch nor a silent overwrite of an item already in the Trash.
func TestMoveToTrashSameBasenameDirs(t *testing.T) {
	home := t.TempDir()
	const id = "io.cadu.coll"
	var srcs []string
	for _, d := range []string{"Application Support", "Caches", "WebKit", "Containers", "Logs"} {
		dir := filepath.Join(home, "Library", d, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "origin"), []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, dir)
	}
	seen := map[string]bool{}
	for _, src := range srcs {
		dst, err := MoveToTrashIn(home, src)
		if err != nil {
			t.Fatalf("MoveToTrashIn(%s): %v", src, err)
		}
		if seen[dst] {
			t.Fatalf("duplicate destination in the Trash: %s", dst)
		}
		seen[dst] = true
	}
	assertTrashHolds(t, home, len(srcs))
}

func TestMoveToTrashSameBasenameFilesNeverOverwrite(t *testing.T) {
	home := t.TempDir()
	const name = "io.cadu.coll.plist"
	var srcs []string
	for _, d := range []string{"Preferences", "Preferences/ByHost", "Caches", "Logs"} {
		p := filepath.Join(home, "Library", d, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, p)
	}
	for _, src := range srcs {
		if _, err := MoveToTrashIn(home, src); err != nil {
			t.Fatalf("MoveToTrashIn(%s): %v", src, err)
		}
	}
	assertTrashHolds(t, home, len(srcs))
}

// assertTrashHolds checks that the Trash has exactly want items and that
// no content was lost (each distinct origin survived).
func assertTrashHolds(t *testing.T, home string, want int) {
	t.Helper()
	trash := filepath.Join(home, ".Trash")
	entries, err := os.ReadDir(trash)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("Trash has %d items, want %d: %v", len(entries), want, names)
	}
	contents := map[string]bool{}
	for _, e := range entries {
		p := filepath.Join(trash, e.Name())
		if e.IsDir() {
			p = filepath.Join(p, "origin")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("unreadable item in the Trash %s: %v", e.Name(), err)
		}
		contents[string(data)] = true
	}
	if len(contents) != want {
		t.Fatalf("content lost/overwritten: %d distinct origins, want %d", len(contents), want)
	}
}

func TestMoveToTrashMissingSourceLeavesNoPlaceholder(t *testing.T) {
	home := t.TempDir()
	if _, err := MoveToTrashIn(home, filepath.Join(home, "does-not-exist")); err == nil {
		t.Fatal("expected an error for a nonexistent source")
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".Trash"))
	if len(entries) != 0 {
		t.Fatalf("Trash should be empty, has %d items", len(entries))
	}
}
