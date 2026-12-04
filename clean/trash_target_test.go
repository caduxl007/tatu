package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/caduxl007/tatu/core"
)

// A Trash: true target used to move the entire ROOT to the Trash — taking
// along subtrees claimed by more specific targets (which have their own
// rules) and ignoring the per-child age the plan measured. Now it behaves
// like the permanent mode: eligible children, one by one, through the funnel.
func TestTrashTargetKeepsClaimedSubtree(t *testing.T) {
	home := newHome(t)
	parent := seedCache(t, home, "Library/Caches/Parent", 100)
	child := seedCache(t, home, "Library/Caches/Parent/Child", 50)
	targets := []Target{
		{ID: "parent", Kind: KindUserCache, Label: "Parent", Path: "~/Library/Caches/Parent", Trash: true},
		{ID: "child", Kind: KindUserCache, Label: "Child", Path: "~/Library/Caches/Parent/Child"},
	}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}
	log, _ := core.NewOpLog()
	total, freed := Execute(plan, false, log)

	// each subtree follows the rules of ITS target: the child is cleaned
	// (permanent, directory preserved), not dragged along with the parent.
	mustExist(t, parent)
	mustExist(t, child)
	mustNotExist(t, filepath.Join(child, "payload.bin"))
	mustNotExist(t, filepath.Join(parent, "payload.bin"))
	mustExist(t, filepath.Join(home, ".Trash", "payload.bin"))
	mustNotExist(t, filepath.Join(home, ".Trash", "Parent"))
	if freed["parent"] != 100 || freed["child"] != 50 || total != 150 {
		t.Fatalf("freed = %v total = %d, want parent=100 child=50", freed, total)
	}
}

func TestTrashTargetOlderThanMatchesPlan(t *testing.T) {
	home := newHome(t)
	root := filepath.Join(home, "Library/Caches/T")
	old := seedCache(t, home, "Library/Caches/T/stale", 100)
	recent := seedCache(t, home, "Library/Caches/T/fresh", 10)
	past := time.Now().Add(-60 * 24 * time.Hour)
	for _, p := range []string{filepath.Join(old, "payload.bin"), old} {
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
	}
	targets := []Target{{ID: "t", Kind: KindUserCache, Label: "T", Path: "~/Library/Caches/T", Trash: true}}
	opts := Options{OlderThan: 30 * 24 * time.Hour}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Size != 100 {
		t.Fatalf("plan measured %d, want 100 (only the old child)", plan[0].Size)
	}
	total, _ := ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	if total != plan[0].Size {
		t.Fatalf("action freed %d, preview predicted %d", total, plan[0].Size)
	}
	mustExist(t, root)
	mustExist(t, recent)
	mustNotExist(t, old)
	mustExist(t, filepath.Join(home, ".Trash", "stale"))
}

// A claim only applied to DIRECT children: with a target at
// Caches/Google/Chrome, the broad target deleted all of Google/ (Chrome
// included, permanently) and freed more than the preview showed.
func TestDeepClaimSurvivesBroadTarget(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/Other", 100)
	chrome := seedCache(t, home, "Library/Caches/Google/Chrome", 1000)
	seedCache(t, home, "Library/Caches/Google/Drive", 10)
	targets := []Target{
		{ID: "broad", Kind: KindUserCache, Label: "Caches", Path: "~/Library/Caches"},
		{ID: "chrome", Kind: KindBrowser, Label: "Chrome", Path: "~/Library/Caches/Google/Chrome", Trash: true},
	}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}
	var broadPlanned int64
	for _, it := range plan {
		if it.Target.ID == "broad" {
			broadPlanned = it.Size
		}
	}
	_, freed := Execute(plan, false, nil)
	if freed["broad"] != broadPlanned {
		t.Errorf("broad target: preview %d, action %d", broadPlanned, freed["broad"])
	}
	mustExist(t, chrome)                                       // the target directory stays
	mustExist(t, filepath.Join(home, ".Trash", "payload.bin")) // Chrome's content went by ITS rule (Trash)
}
