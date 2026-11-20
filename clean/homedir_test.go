package clean

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// Embutidor com Options.HomeDir: plano, execução e oplog usam o home
// INJETADO, nunca o do processo — senão o preview valida um caminho e a
// ação outro (ADR-014).
func TestHomeDirInjectedPlanMatchesExecute(t *testing.T) {
	procHome := newHome(t) // $HOME do processo
	injHome := t.TempDir() // home do embutidor
	injCache := seedCache(t, injHome, "Library/Caches/Inj", 100)
	procCache := seedCache(t, procHome, "Library/Caches/Proc", 100)

	opts := Options{HomeDir: injHome}
	targets := []Target{
		// absoluto sob o home injetado: válido para o embutidor
		{ID: "inj", Kind: KindUserCache, Label: "Inj", Path: injCache},
		// absoluto sob o home do PROCESSO: fora do home injetado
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
		t.Fatalf("target sob o home injetado deveria ser válido e medido: %+v", it)
	}
	if it := byID["proc"]; it.Error == "" {
		t.Fatalf("target fora do home injetado deveria ser recusado JÁ no plano: %+v", it)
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
			t.Errorf("oplog registrou caminho fora do home injetado: %+v", r)
		}
	}
}

// HOME ausente: WhitelistPath virava ".config/tatu/whitelist" relativo —
// quase sempre inexistente, então a whitelist ficava VAZIA em silêncio.
func TestPlanFailsClosedWithUnsafeHome(t *testing.T) {
	t.Setenv("HOME", "")
	if _, err := Plan(DefaultTargets()); err == nil {
		t.Error("HOME ausente: plano deveria falhar (whitelist não localizável)")
	}
	for _, home := range []string{"/", "relativo"} {
		if _, err := PlanWithOpts(context.Background(), DefaultTargets(), Options{HomeDir: home}); err == nil {
			t.Errorf("HomeDir %q: plano deveria falhar", home)
		}
	}
}
