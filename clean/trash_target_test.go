package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/caduxl007/tatu/core"
)

// Target com Trash: true movia a RAIZ inteira para a Lixeira — levando
// junto subtrees reivindicados por targets mais específicos (que têm
// regras próprias) e ignorando a idade por filho que o plano mediu. Agora se
// comporta como o permanente: filhos elegíveis, um a um, pelo funil.
func TestTrashTargetKeepsClaimedSubtree(t *testing.T) {
	home := newHome(t)
	parent := seedCache(t, home, "Library/Caches/Pai", 100)
	child := seedCache(t, home, "Library/Caches/Pai/Filho", 50)
	targets := []Target{
		{ID: "pai", Kind: KindUserCache, Label: "Pai", Path: "~/Library/Caches/Pai", Trash: true},
		{ID: "filho", Kind: KindUserCache, Label: "Filho", Path: "~/Library/Caches/Pai/Filho"},
	}
	plan, err := Plan(targets)
	if err != nil {
		t.Fatal(err)
	}
	log, _ := core.NewOpLog()
	total, freed := Execute(plan, false, log)

	// cada subtree segue as regras do SEU target: o filho é limpo
	// (permanente, diretório preservado), não arrastado com o pai.
	mustExist(t, parent)
	mustExist(t, child)
	mustNotExist(t, filepath.Join(child, "payload.bin"))
	mustNotExist(t, filepath.Join(parent, "payload.bin"))
	mustExist(t, filepath.Join(home, ".Trash", "payload.bin"))
	mustNotExist(t, filepath.Join(home, ".Trash", "Pai"))
	if freed["pai"] != 100 || freed["filho"] != 50 || total != 150 {
		t.Fatalf("freed = %v total = %d, want pai=100 filho=50", freed, total)
	}
}

func TestTrashTargetOlderThanMatchesPlan(t *testing.T) {
	home := newHome(t)
	root := filepath.Join(home, "Library/Caches/T")
	old := seedCache(t, home, "Library/Caches/T/velho", 100)
	recent := seedCache(t, home, "Library/Caches/T/novo", 10)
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
		t.Fatalf("plano mediu %d, want 100 (só o filho velho)", plan[0].Size)
	}
	total, _ := ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	if total != plan[0].Size {
		t.Fatalf("ação liberou %d, preview previu %d", total, plan[0].Size)
	}
	mustExist(t, root)
	mustExist(t, recent)
	mustNotExist(t, old)
	mustExist(t, filepath.Join(home, ".Trash", "velho"))
}

// Reivindicação só valia para filhos DIRETOS: com um alvo em
// Caches/Google/Chrome, o alvo amplo apagava Google/ inteiro (Chrome junto,
// permanente) e liberava mais do que a prévia mostrou.
func TestDeepClaimSurvivesBroadTarget(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/Outro", 100)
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
		t.Errorf("alvo amplo: prévia %d, ação %d", broadPlanned, freed["broad"])
	}
	mustExist(t, chrome)                                       // diretório do alvo fica
	mustExist(t, filepath.Join(home, ".Trash", "payload.bin")) // conteúdo do Chrome foi pela regra DELE (Lixeira)
}
