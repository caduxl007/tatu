package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// purgeHome creates $HOME at <tmp>/home: the home's parent is still the
// test's own temp directory (never anything real), even if the guard fails.
func purgeHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	return home
}

func mkdirWithFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeRemoveRemovesProjectArtifact(t *testing.T) {
	home := purgeHome(t)
	nm := filepath.Join(home, "www", "app", "node_modules")
	mkdirWithFile(t, nm)
	if err := PurgeRemove(nm, 1, nil); err != nil {
		t.Fatalf("legitimate artifact should have been removed: %v", err)
	}
	if _, err := os.Stat(nm); !os.IsNotExist(err) {
		t.Fatal("node_modules should be gone")
	}
}

// The purge funnel deletes PERMANENTLY and sits outside clean's allowlist:
// it must itself refuse everything that is not a project artifact, no
// matter who called it (ADR-016).
func TestPurgeRemoveRefusesNonArtifacts(t *testing.T) {
	home := purgeHome(t)
	docs := filepath.Join(home, "Documents")
	mkdirWithFile(t, docs)
	libArtifact := filepath.Join(home, "Library", "Application Support", "App", "build")
	mkdirWithFile(t, libArtifact)
	src := filepath.Join(home, "www", "app", "src")
	mkdirWithFile(t, src)
	// symlink named like an artifact pointing at user data
	link := filepath.Join(home, "www", "app", "node_modules")
	if err := os.Symlink(docs, link); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{
		docs,
		home,
		filepath.Dir(home),
		libArtifact,
		src,
		link,
		filepath.Join("www", "app", "dist"),
		filepath.Join(home, "www", "..", "Documents"),
	} {
		if err := PurgeRemove(p, 0, nil); err == nil {
			t.Errorf("PurgeRemove(%q) should refuse", p)
		}
	}
	for _, p := range []string{docs, libArtifact, src, link, filepath.Join(docs, "f")} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s should still be in place: %v", p, err)
		}
	}
}

func TestValidatePurgeRoot(t *testing.T) {
	home := purgeHome(t)
	for _, ok := range []string{
		filepath.Join(home, "www"),
		filepath.Join(home, "code", "clients"),
		"/Volumes/Projects/code", // subfolder of an external volume
	} {
		if err := ValidatePurgeRoot(ok); err != nil {
			t.Errorf("root %q should be accepted: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"",
		"/",
		"www",
		home,
		filepath.Dir(home),
		filepath.Join(home, "Library"),
		filepath.Join(home, "Library", "Application Support"),
		filepath.Join(home, "www", "..", "Library"),
		"/System/Library",
	} {
		if err := ValidatePurgeRoot(bad); err == nil {
			t.Errorf("root %q should be refused", bad)
		}
	}
}

// APFS is case-insensitive: `~/library/...` is ~/Library, but the
// comparison was string-based — the funnel PERMANENTLY deleted what the
// canonical spelling refuses, and a root with the home in another case
// swept ~/Library.
func TestPurgeGuardsIgnoreLetterCase(t *testing.T) {
	home := purgeHome(t)
	real := filepath.Join(home, "Library", "Application Support", "App", "build")
	mkdirWithFile(t, real)
	variant := filepath.Join(home, "library", "application support", "App", "build")
	if err := PurgeRemove(variant, 0, nil); err == nil {
		t.Error("PurgeRemove accepted ~/library/... (same folder as ~/Library)")
	}
	if _, err := os.Stat(filepath.Join(real, "f")); err != nil {
		t.Fatalf("app data deleted via alternative spelling: %v", err)
	}
	upperHome := filepath.Join(filepath.Dir(home), "HOME")
	for _, root := range []string{"~/LIBRARY", "~/library/Application Support", upperHome} {
		if err := ValidatePurgeRoot(root); err == nil {
			t.Errorf("ValidatePurgeRoot(%q) should refuse (it is ~/Library or the home)", root)
		}
	}
	if err := ValidatePurgeRoot(filepath.Join(upperHome, "www")); err != nil {
		t.Errorf("a home subfolder in another case is a legitimate root: %v", err)
	}
}

// Purge roots used to be a blocklist: /Applications (node_modules inside
// Electron apps), /opt/homebrew (global packages), ~/Documents (authored
// data with build/dist) were accepted. Now it is an allowlist (ADR-025).
func TestPurgeRootsAreAnAllowlist(t *testing.T) {
	home := purgeHome(t)
	for _, bad := range []string{
		"/Applications", "/opt/homebrew", "/usr/local", "/Users/Shared", "/private/etc",
		"~/Documents", "~/Desktop", "~/Downloads", "~/Pictures", "~/Applications",
		"/Volumes/External", // root of the whole volume
		filepath.Join(home, "www", "Tool.app", "Contents"),
	} {
		if err := ValidatePurgeRoot(bad); err == nil {
			t.Errorf("root %q should be refused", bad)
		}
	}
	for _, ok := range []string{"~/www", "~/Documents/code", "/Volumes/External/projects"} {
		if err := ValidatePurgeRoot(ok); err != nil {
			t.Errorf("root %q should be accepted: %v", ok, err)
		}
	}
}

// The funnel requires the same for each artifact: outside home/an external
// volume or inside an .app is refused, wherever the path comes from.
func TestPurgeRemoveRefusesOutsideAllowedAreas(t *testing.T) {
	home := purgeHome(t)
	inApp := filepath.Join(home, "www", "Tool.app", "Contents", "Resources", "node_modules")
	mkdirWithFile(t, inApp)
	outside := filepath.Join(filepath.Dir(home), "outside", "node_modules")
	mkdirWithFile(t, outside)
	for _, p := range []string{inApp, outside} {
		if err := PurgeRemove(p, 0, nil); err == nil {
			t.Errorf("PurgeRemove(%q) should refuse", p)
		}
		if _, err := os.Stat(filepath.Join(p, "f")); err != nil {
			t.Errorf("%s deleted: %v", p, err)
		}
	}
}

// A deletion interrupted midway (locked subfolder) deleted part and the
// oplog said "kept". Now: a "partial" record and an identifiable error.
func TestPurgeRemoveLogsPartialRemoval(t *testing.T) {
	home := purgeHome(t)
	nm := filepath.Join(home, "www", "app", "node_modules")
	mkdirWithFile(t, nm)
	locked := filepath.Join(nm, "locked")
	mkdirWithFile(t, locked)
	os.Chmod(locked, 0o500) // lists, but does not allow deleting inside
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	log, _ := NewOpLogAt(filepath.Join(home, "ops.log"))

	err := PurgeRemove(nm, 10, log)
	if !errors.Is(err, ErrPartialRemoval) {
		t.Fatalf("err = %v, want ErrPartialRemoval", err)
	}
	recs, _ := log.Read()
	if len(recs) != 1 || recs[0].Action != "partial" {
		t.Fatalf("oplog should record the partial removal: %+v", recs)
	}
}

// Rule 9: a log failure warns, it does not stay silent.
func TestOpLogRemembersAppendFailure(t *testing.T) {
	dir := t.TempDir()
	log, _ := NewOpLogAt(filepath.Join(dir, "ops.log"))
	os.Mkdir(filepath.Join(dir, "ops.log"), 0o755) // writing will fail
	log.Append(OpRecord{Mode: ModeDryRun, Path: "/x"})
	if log.Err() == nil {
		t.Fatal("oplog write failure was not recorded")
	}
}
