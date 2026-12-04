package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/caduxl007/tatu/core"
)

// setOld sets the mtime of a file/directory to `age` in the past.
func setOld(t *testing.T, path string, age time.Duration) {
	t.Helper()
	past := time.Now().Add(-age)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
}

// With --older-than, children that are too active stay; old ones enter the
// plan AND the execution. Preview and action agree (same predicate).
func TestOlderThanFiltersPlanAndExecute(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/App", 0)

	oldFile := filepath.Join(cache, "old")
	if err := os.WriteFile(oldFile, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	freshFile := filepath.Join(cache, "fresh")
	if err := os.WriteFile(freshFile, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	oldDir := filepath.Join(cache, "OldDir")
	os.MkdirAll(oldDir, 0o755)
	os.WriteFile(filepath.Join(oldDir, "x"), make([]byte, 100), 0o644)
	setOld(t, oldFile, 40*24*time.Hour)
	setOld(t, oldDir, 40*24*time.Hour)
	setOld(t, filepath.Join(oldDir, "x"), 40*24*time.Hour) // age = most recent activity INSIDE
	// fresh keeps an mtime of now

	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	plan, err := PlanWithOpts(context.Background(), targets, Options{OlderThan: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	// 4096 (old file) + 100 (old dir); fresh (2048) is left out
	if plan[0].Size != 4096+100 {
		t.Fatalf("planned size = %d, want 4196 (only the idle)", plan[0].Size)
	}

	log, _ := core.NewOpLog()
	total, freed := ExecuteWithOpts(context.Background(), plan, false, log, Options{OlderThan: 30 * 24 * time.Hour})
	if total != 4196 || freed["app"] != 4196 {
		t.Fatalf("total=%d, want 4196", total)
	}
	mustNotExist(t, oldFile)
	mustNotExist(t, oldDir)
	mustExist(t, freshFile) // active: preserved
}

// Without OlderThan (default), behavior is the same as before: everything is included.
func TestNoOlderThanCleansEverything(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/App", 1024)
	setOld(t, filepath.Join(cache, "payload.bin"), time.Hour) // recent
	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	plan, err := PlanWithOpts(context.Background(), targets, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Size != 1024 {
		t.Fatalf("size = %d, want 1024", plan[0].Size)
	}
}

// With --older-than, the age of a child with an unreadable subfolder cannot
// be verified: it stays (rule 8), instead of being judged by its readable part.
func TestPartialChildIsNotEligibleByAge(t *testing.T) {
	home := newHome(t)
	child := seedCache(t, home, "Library/Caches/App/stale", 100)
	past := time.Now().Add(-60 * 24 * time.Hour)
	os.Chtimes(filepath.Join(child, "payload.bin"), past, past)
	locked := filepath.Join(child, "locked")
	os.MkdirAll(locked, 0o755)
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	os.Chtimes(child, past, past)

	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	opts := Options{OlderThan: 30 * 24 * time.Hour}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	mustExist(t, filepath.Join(child, "payload.bin"))
}

// A target root that is a symlink: the plan (WalkDir does not follow the
// root) measured the link; the execution (ReadDir follows) deleted the
// destination's content.
func TestSymlinkedTargetRootIsRefused(t *testing.T) {
	home := newHome(t)
	realDir := seedCache(t, home, "Library/Caches/real", 100000)
	os.Symlink(realDir, filepath.Join(home, "Library", "Caches", "Link"))
	targets := []Target{{ID: "link", Kind: KindUserCache, Label: "Link", Path: "~/Library/Caches/Link"}}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Error == "" {
		t.Fatalf("a symlinked root should be refused in the plan: %+v", plan[0])
	}
	plan[0].Error = "" // forged PlanItem: execution refuses too
	Execute(plan, false, nil)
	mustExist(t, filepath.Join(realDir, "payload.bin"))
}

// Symlink child: the plan used the LINK's date, the execution the
// destination's (os.Stat). Preview ≠ action. Now both use the link itself (Lstat).
func TestSymlinkChildAgeUsesTheLinkItself(t *testing.T) {
	home := newHome(t)
	target := seedCache(t, home, "Library/Logs/aged", 10)
	past := time.Now().Add(-90 * 24 * time.Hour)
	os.Chtimes(filepath.Join(target, "payload.bin"), past, past)
	os.Chtimes(target, past, past)
	root := filepath.Join(home, "Library", "Caches", "App")
	os.MkdirAll(root, 0o755)
	link := filepath.Join(root, "fresh-link") // the link is new; the destination is old
	os.Symlink(target, link)
	if childEligible(root, link, 30*24*time.Hour) {
		t.Error("a freshly created link is not eligible by age (the plan measures it by the link itself)")
	}
}
