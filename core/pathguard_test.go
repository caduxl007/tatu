package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateCleanPathAllowsUserCaches(t *testing.T) {
	if err := ValidateCleanPath("~/Library/Caches/com.apple.Safari"); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

func TestValidateCleanPathRejectsSystem(t *testing.T) {
	for _, p := range []string{
		"/System/Library",
		"/Library/Apple/usr/share",
		"/private/var/db/powerlog/foo",
		"/etc",
		"/Users",
		"~/Documents",
	} {
		if err := ValidateCleanPath(p); err == nil {
			t.Fatalf("expected refusal for %q", p)
		}
	}
}

func TestValidateCleanPathRejectsEscape(t *testing.T) {
	// symlink pointing outside the allowed roots
	if err := ValidateCleanPath("~/Library/Caches/../../../System"); err == nil {
		t.Fatal("expected refusal for traversal escape")
	}
}

// REAL symlink from inside the allowlist pointing outside: validation
// decides by the resolved destination — lexical traversal (../../../) is not enough.
func TestValidateCleanPathRealSymlinkEscape(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cache := filepath.Join(home, "Library", "Caches")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "Documents", "secret")
	os.MkdirAll(outside, 0o755)
	link := filepath.Join(cache, "pointer")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlink unavailable")
	}
	if err := ValidateCleanPath(link); err == nil {
		t.Fatal("symlink outside the allowlist must be refused")
	}
	// the legitimate target remains valid
	if err := ValidateCleanPath(cache); err != nil {
		t.Fatalf("legitimate cache refused: %v", err)
	}
}

// An injected home validates against the injected home, not the process one.
func TestValidateCleanPathInInjectedHome(t *testing.T) {
	homeA := t.TempDir()
	homeB := t.TempDir()
	cacheA := filepath.Join(homeA, "Library", "Caches", "App")
	os.MkdirAll(cacheA, 0o755)
	if err := ValidateCleanPathIn(homeA, cacheA); err != nil {
		t.Fatalf("under the injected home it should validate: %v", err)
	}
	if err := ValidateCleanPathIn(homeB, cacheA); err == nil {
		t.Fatal("outside the injected home it should refuse")
	}
}

func TestPathWithinEdges(t *testing.T) {
	cases := []struct {
		p, dir string
		want   bool
	}{
		{"/Users/a", "/", true},
		{"/Users/a/b", "/Users/a", true},
		{"/Users/a", "/Users/a", true},
		{"/Users/ab", "/Users/a", false}, // prefix without a separator does not count
		{"/USERS/A/x", "/Users/a", true}, // different case
		{"/Users", "/Users/a", false},
		{"/does/not/exist/x", "/does/not/exist", true},
	}
	for _, c := range cases {
		if got := PathWithin(c.p, c.dir); got != c.want {
			t.Errorf("PathWithin(%q, %q) = %v, want %v", c.p, c.dir, got, c.want)
		}
	}
}

// HOME "/" (or relative, or missing with cwd "/") turned the allowlist
// into the SYSTEM's /Library/*. Unsafe home = refuse everything (fail-closed).
func TestUnsafeHomeRefusesEverything(t *testing.T) {
	for _, home := range []string{"/", "relative", "/does/not/exist/home"} {
		if err := ValidateCleanPathIn(home, "/Library/Caches/com.foo"); err == nil {
			t.Errorf("home %q: system /Library/Caches accepted", home)
		}
		if err := ValidateCleanPathIn(home, "~/Library/Caches/com.foo"); err == nil {
			t.Errorf("home %q: ~/Library/Caches accepted", home)
		}
	}
	t.Setenv("HOME", "")
	if err := ValidateCleanPath("~/Library/Caches/com.foo"); err == nil {
		t.Error("HOME missing: path accepted")
	}
	if err := ValidatePurgeRoot("/Users/x/www"); err == nil {
		t.Error("HOME missing: purge root accepted")
	}
}

// Defense in depth: the funnel refuses the oplog's own directory.
func TestFunnelRefusesOwnOplogDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := OpLogDir("")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "operations.log"), []byte("{}\n"), 0o600)
	if err := RemoveCleanPathIn("", dir); err == nil {
		t.Error("RemoveCleanPathIn deleted the operations.log directory")
	}
	if _, err := TrashCleanPathIn("", dir); err == nil {
		t.Error("TrashCleanPathIn moved the operations.log directory")
	}
	if _, err := os.Stat(filepath.Join(dir, "operations.log")); err != nil {
		t.Fatal("operations.log vanished")
	}
}

// RemoveCleanPathIn used to validate the EXPANDED path (~ → home) but deleted
// the raw string: "~/Library/Caches/X" deleted ./~/Library/Caches/X from the cwd.
func TestFunnelRemovesExactlyWhatItValidated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	orig, _ := os.Getwd()
	os.Chdir(cwd)
	t.Cleanup(func() { os.Chdir(orig) })
	decoy := filepath.Join(cwd, "~", "Library", "Caches", "X")
	os.MkdirAll(decoy, 0o755)
	real := filepath.Join(home, "Library", "Caches", "X")
	os.MkdirAll(real, 0o755)

	if err := RemoveCleanPathIn("", "~/Library/Caches/X"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(decoy); err != nil {
		t.Error("deleted the cwd-relative path instead of the validated one")
	}
	if _, err := os.Stat(real); err == nil {
		t.Error("the validated path should have been removed")
	}
	if err := RemoveCleanPathIn("", "Library/Caches/X"); err == nil {
		t.Error("relative path should be refused")
	}
}

// An allowed root that is a symlink (~/Library/Logs -> ~) used to widen the
// allowlist: the user-logs target would clean the entire home.
func TestSymlinkedAllowedRootIsRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, "Library"), 0o755)
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	os.Symlink(home, filepath.Join(home, "Library", "Logs"))
	if err := ValidateCleanPath("~/Library/Logs/Documents"); err == nil {
		t.Error("a symlinked allowed root cannot validate anything")
	}
	if err := ValidateCleanPath("~/Library/Logs"); err == nil {
		t.Error("a symlinked allowed root cannot validate itself")
	}
}
