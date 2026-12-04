package clean

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// newHome creates a hermetic temporary $HOME and returns its path.
func newHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// seedCache creates a fake cache with a file of known size.
func seedCache(t *testing.T, home, rel string, size int64) string {
	t.Helper()
	dir := filepath.Join(home, rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "payload.bin"), make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be gone, stat err=%v", path, err)
	}
}

// Dry-run NEVER deletes anything and records the preview in the oplog.
func TestExecuteDryRunDeletesNothing(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/FakeApp", 4096)
	payload := filepath.Join(cache, "payload.bin")

	log, err := core.NewOpLog()
	if err != nil {
		t.Fatal(err)
	}
	targets := []Target{{ID: "fake", Kind: KindUserCache, Label: "Fake", Path: "~/Library/Caches/FakeApp"}}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}

	var gotBytes int64
	for _, it := range plan {
		if it.Error != "" {
			t.Fatalf("unexpected refusal: %s", it.Error)
		}
		gotBytes = it.Size
	}
	if gotBytes != 4096 {
		t.Fatalf("planned size = %d, want 4096", gotBytes)
	}

	total, _ := Execute(plan, true, log)
	if total != 4096 {
		t.Fatalf("dry-run total = %d, want 4096", total)
	}

	mustExist(t, payload) // nothing was deleted

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Mode != core.ModeDryRun {
		t.Fatalf("expected dry-run oplog record, got %+v", recs)
	}
}

// A real cleanup removes the cache CONTENT but preserves the directory,
// and records a permanent removal in the oplog.
func TestExecuteRemovesContentKeepsDir(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/FakeApp", 2048)

	log, _ := core.NewOpLog()
	targets := []Target{{ID: "fake", Kind: KindUserCache, Label: "Fake", Path: "~/Library/Caches/FakeApp"}}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}

	total, freed := Execute(plan, false, log)
	if total != 2048 || freed["fake"] != 2048 {
		t.Fatalf("total=%d freed=%v, want 2048", total, freed)
	}
	mustExist(t, cache)                                  // directory preserved
	mustNotExist(t, filepath.Join(cache, "payload.bin")) // content removed

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Mode != core.ModePermanent || recs[0].Action != "removed" {
		t.Fatalf("expected permanent removal record, got %+v", recs)
	}
}

// A Trash=true target goes to the Trash, it does not vanish.
func TestExecuteTrashTarget(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/Trashed", 1024)
	trashPath := filepath.Join(home, ".Trash")

	log, _ := core.NewOpLog()
	targets := []Target{{ID: "trashed", Kind: KindUserCache, Label: "Trashed", Path: "~/Library/Caches/Trashed", Trash: true}}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}

	total, _ := Execute(plan, false, log)
	if total != 1024 {
		t.Fatalf("total = %d, want 1024", total)
	}
	// content goes to the Trash (recoverable); the cache directory stays,
	// same as permanent mode
	mustExist(t, filepath.Join(home, "Library/Caches/Trashed"))
	mustNotExist(t, filepath.Join(home, "Library/Caches/Trashed/payload.bin"))
	mustExist(t, filepath.Join(trashPath, "payload.bin"))

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Mode != core.ModeTrash {
		t.Fatalf("expected trash record, got %+v", recs)
	}
}

// A target outside the allowlist is refused in the plan and NOTHING runs for it.
func TestExecuteRefusesOutsideAllowlist(t *testing.T) {
	home := newHome(t)
	doc := seedCache(t, home, "Documents/Important", 8192)
	payload := filepath.Join(doc, "payload.bin")

	log, _ := core.NewOpLog()
	targets := []Target{{ID: "docs", Kind: KindUserCache, Label: "Docs", Path: "~/Documents/Important"}}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}

	if plan[0].Error == "" {
		t.Fatal("expected refusal for ~/Documents target")
	}

	total, freed := Execute(plan, false, log)
	if total != 0 || freed["docs"] != 0 {
		t.Fatalf("refused target executed: total=%d freed=%v", total, freed)
	}
	mustExist(t, payload) // document intact

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Mode != core.ModeSkipped || recs[0].Action != "kept" {
		t.Fatalf("expected skipped/kept record, got %+v", recs)
	}
}

// A nonexistent target is not an error: measures zero and is a no-op.
func TestPlanMissingTargetIsZero(t *testing.T) {
	newHome(t)
	plan, err := Plan([]Target{{ID: "ghost", Kind: KindUserCache, Label: "Ghost", Path: "~/Library/Caches/Ghost"}})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Error != "" {
		t.Fatalf("missing target should plan cleanly, got %q", plan[0].Error)
	}
	if plan[0].Size != 0 || plan[0].Files != 0 {
		t.Fatalf("missing target size = %d/%d, want 0/0", plan[0].Size, plan[0].Files)
	}
}

// Symlink inside a cache pointing outside: validation decides by the
// resolved destination. Here the target is the legitimate cache itself
// (allowed); the escape is covered in core/pathguard_test.go.
func TestPlanSortsBySize(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/Big", 10000)
	seedCache(t, home, "Library/Caches/Small", 100)

	plan, err := Plan([]Target{
		{ID: "small", Kind: KindUserCache, Label: "Small", Path: "~/Library/Caches/Small"},
		{ID: "big", Kind: KindUserCache, Label: "Big", Path: "~/Library/Caches/Big"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Target.ID != "big" || plan[1].Target.ID != "small" {
		t.Fatalf("plan not sorted by size: [%s, %s]", plan[0].Target.ID, plan[1].Target.ID)
	}
}

// A refused child in the middle of the target (symlink outside) used to
// abort the rest and the oplog recorded 0 bytes — even after having
// deleted part of it.
func TestRefusedChildDoesNotHideWhatWasDeleted(t *testing.T) {
	home := newHome(t)
	root := filepath.Join(home, "Library", "Caches", "App")
	seedCache(t, home, "Library/Caches/App/a_data", 100)
	seedCache(t, home, "Library/Caches/App/zz_more", 50)
	docs := seedCache(t, home, "Documents/important", 10)
	os.Symlink(docs, filepath.Join(root, "m_link"))
	log, _ := core.NewOpLog()
	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	plan, _ := Plan(targets)
	total, _ := Execute(plan, false, log)

	mustExist(t, filepath.Join(docs, "payload.bin"))
	mustNotExist(t, filepath.Join(root, "zz_more")) // did not stop midway
	if total != 150 {
		t.Fatalf("total = %d, want 150 (what was actually deleted)", total)
	}
	recs, _ := log.Read()
	var refusedChild, targetBytes bool
	for _, r := range recs {
		if r.Mode == core.ModeSkipped && strings.HasSuffix(r.Path, "m_link") {
			refusedChild = true
		}
		if r.Mode == core.ModePermanent && r.Bytes == 150 {
			targetBytes = true
		}
	}
	if !refusedChild || !targetBytes {
		t.Fatalf("oplog should have the refused child and the real bytes: %+v", recs)
	}
}

// INCIDENT: the default user-logs target (~/Library/Logs) used to delete
// ~/Library/Logs/tatu — the operations.log, the audit history. Every real
// cleanup wiped the history (ADR-027).
func TestCleanNeverDeletesItsOwnOperationsLog(t *testing.T) {
	home := newHome(t)
	oplog := filepath.Join(home, "Library", "Logs", "tatu", "operations.log")
	os.MkdirAll(filepath.Dir(oplog), 0o700)
	os.WriteFile(oplog, []byte(`{"mode":"permanent"}`+"\n"), 0o600)
	other := seedCache(t, home, "Library/Logs/OtherApp", 100)

	plan, err := Plan(DefaultTargets())
	if err != nil {
		t.Fatal(err)
	}
	log, _ := core.NewOpLog()
	Execute(plan, false, log)

	mustExist(t, oplog)
	mustNotExist(t, filepath.Join(other, "payload.bin"))
	if log.Err() != nil {
		t.Fatalf("the oplog broke during cleanup: %v", log.Err())
	}
}
