package clean

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// Invariant: every default target must pass the pathguard.
// A new target that does not pass fails here before it hurts a user.
func TestDefaultTargetsAllValidate(t *testing.T) {
	newHome(t)
	plan, err := Plan(DefaultTargets())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range plan {
		if it.Error != "" {
			t.Errorf("target %s refused: %s", it.Target.ID, it.Error)
		}
	}
}

// The broad target does not measure the subtree of specific targets:
// without this the plan total would count the same bytes twice.
func TestNestedTargetsNotDoubleCounted(t *testing.T) {
	home := newHome(t)
	big := seedCache(t, home, "Library/Caches/Yarn", 10000)
	seedCache(t, home, "Library/Caches/Other", 3000)
	_ = big

	targets := []Target{
		{ID: "caches", Kind: KindUserCache, Label: "Caches", Path: "~/Library/Caches"},
		{ID: "yarn", Kind: KindDevCache, Label: "Yarn", Path: "~/Library/Caches/Yarn"},
	}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	byID := map[string]int64{}
	for _, it := range plan {
		total += it.Size
		byID[it.Target.ID] = it.Size
	}
	if total != 13000 {
		t.Fatalf("total = %d, want 13000 (10000 + 3000, no double-counting)", total)
	}
	if byID["yarn"] != 10000 {
		t.Fatalf("yarn = %d, want 10000", byID["yarn"])
	}
	if byID["caches"] != 3000 {
		t.Fatalf("caches = %d, want 3000 (Yarn excluded)", byID["caches"])
	}
}

// At execution, the broad target preserves the specific one's subtree.
func TestExecuteNestedTargetPreservedByBroad(t *testing.T) {
	home := newHome(t)
	yarn := seedCache(t, home, "Library/Caches/Yarn", 10000)
	seedCache(t, home, "Library/Caches/Other", 3000)

	log, _ := core.NewOpLog()
	targets := []Target{
		{ID: "caches", Kind: KindUserCache, Label: "Caches", Path: "~/Library/Caches"},
		{ID: "yarn", Kind: KindDevCache, Label: "Yarn", Path: "~/Library/Caches/Yarn"},
	}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}

	total, freed := Execute(plan, false, log)
	if total != 13000 || freed["caches"] != 3000 || freed["yarn"] != 10000 {
		t.Fatalf("total=%d freed=%v, want 13000 {caches:3000, yarn:10000}", total, freed)
	}
	// Yarn was cleaned by its OWN target (content), directory preserved;
	// the broad target did not delete the other target's Yarn directory.
	mustExist(t, yarn)
	if entries, _ := os.ReadDir(yarn); len(entries) != 0 {
		t.Fatalf("yarn dir should be empty after clean, has %d entries", len(entries))
	}
	mustNotExist(t, filepath.Join(home, "Library/Caches/Other/payload.bin"))
}
