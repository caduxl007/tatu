package clean

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// An embedder with Options.HomeDir: plan, execution and oplog use the
// INJECTED home, never the process's — otherwise the preview validates one
// path and the action another (ADR-014).
func TestHomeDirInjectedPlanMatchesExecute(t *testing.T) {
	procHome := newHome(t) // the process $HOME
	injHome := t.TempDir() // the embedder's home
	injCache := seedCache(t, injHome, "Library/Caches/Inj", 100)
	procCache := seedCache(t, procHome, "Library/Caches/Proc", 100)

	opts := Options{HomeDir: injHome}
	targets := []Target{
		// absolute under the injected home: valid for the embedder
		{ID: "inj", Kind: KindUserCache, Label: "Inj", Path: injCache},
		// absolute under the PROCESS home: outside the injected home
		{ID: "proc", Kind: KindUserCache, Label: "Proc", Path: procCache},
	}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]PlanItem{}
	for _, it := range plan {
		byID[it.Target.ID] = it
	}
	if it := byID["inj"]; it.Error != "" || it.Size != 100 {
		t.Fatalf("target under the injected home should be valid and measured: %+v", it)
	}
	if it := byID["proc"]; it.Error == "" {
		t.Fatalf("target outside the injected home should be refused ALREADY in the plan: %+v", it)
	}

	log, _ := core.NewOpLogAt(filepath.Join(injHome, "ops.log"))
	ExecuteWithOpts(context.Background(), plan, false, log, opts)
	mustNotExist(t, filepath.Join(injCache, "payload.bin"))
	mustExist(t, filepath.Join(procCache, "payload.bin"))
}

func TestHomeDirInjectedOplogPaths(t *testing.T) {
	newHome(t)
	injHome := t.TempDir()
	seedCache(t, injHome, "Library/Caches/Inj", 100)
	opts := Options{HomeDir: injHome}
	targets := []Target{{ID: "inj", Kind: KindUserCache, Label: "Inj", Path: "~/Library/Caches/Inj"}}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	log, _ := core.NewOpLogAt(filepath.Join(injHome, "ops.log"))
	for _, dry := range []bool{true, false} {
		ExecuteWithOpts(context.Background(), plan, dry, log, opts)
	}
	recs, _ := log.Read()
	if len(recs) != 2 {
		t.Fatalf("recs = %+v, want 2", recs)
	}
	for _, r := range recs {
		if !strings.HasPrefix(r.Path, injHome) {
			t.Errorf("oplog recorded a path outside the injected home: %+v", r)
		}
	}
}

// HOME missing: WhitelistPath became a relative ".config/tatu/whitelist" —
// almost always nonexistent, so the whitelist silently ended up EMPTY.
func TestPlanFailsClosedWithUnsafeHome(t *testing.T) {
	t.Setenv("HOME", "")
	if _, err := Plan(DefaultTargets()); err == nil {
		t.Error("HOME missing: plan should fail (whitelist not locatable)")
	}
	for _, home := range []string{"/", "relative"} {
		if _, err := PlanWithOpts(context.Background(), DefaultTargets(), Options{HomeDir: home}); err == nil {
			t.Errorf("HomeDir %q: plan should fail", home)
		}
	}
}
