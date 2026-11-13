package clean

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cadu/tatu/internal/core"
)

// Invariante: todo target padrão precisa passar pelo pathguard.
// Um target novo que não passa falha aqui antes de ferir um usuário.
func TestDefaultTargetsAllValidate(t *testing.T) {
	newHome(t)
	plan, err := Plan(DefaultTargets())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range plan {
		if it.Error != "" {
			t.Errorf("target %s recusado: %s", it.Target.ID, it.Error)
		}
	}
}

// O target amplo não mede o subtree de targets específicos:
// sem isso o total do plano contaria o mesmo bytes duas vezes.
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
		t.Fatalf("total = %d, want 13000 (10000 + 3000, sem dupla contagem)", total)
	}
	if byID["yarn"] != 10000 {
		t.Fatalf("yarn = %d, want 10000", byID["yarn"])
	}
	if byID["caches"] != 3000 {
		t.Fatalf("caches = %d, want 3000 (Yarn excluído)", byID["caches"])
	}
}

// Na execução, o target amplo preserva o subtree do específico.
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
	// Yarn foi limpo pelo PRÓPRIO target (conteúdo), diretório preservado;
	// o broad target não apagou o diretório Yarn do outro target.
	mustExist(t, yarn)
	if entries, _ := os.ReadDir(yarn); len(entries) != 0 {
		t.Fatalf("yarn dir should be empty after clean, has %d entries", len(entries))
	}
	mustNotExist(t, filepath.Join(home, "Library/Caches/Other/payload.bin"))
}
