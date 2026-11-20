package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/caduxl007/tatu/core"
)

// setOld define mtime de um arquivo/diretório para `age` no passado.
func setOld(t *testing.T, path string, age time.Duration) {
	t.Helper()
	past := time.Now().Add(-age)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
}

// Com --older-than, filhos ativos demais ficam; velhos entram no plano
// E na execução. Preview e ação concordam (mesmo predicado).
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
	setOld(t, filepath.Join(oldDir, "x"), 40*24*time.Hour) // idade = atividade mais recente DENTRO
	// fresh fica com mtime de agora

	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	plan, err := PlanWithOpts(context.Background(), targets, Options{OlderThan: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	// 4096 (arquivo velho) + 100 (dir velho); fresh (2048) fica de fora
	if plan[0].Size != 4096+100 {
		t.Fatalf("planned size = %d, want 4196 (só o idle)", plan[0].Size)
	}

	log, _ := core.NewOpLog()
	total, freed := ExecuteWithOpts(context.Background(), plan, false, log, Options{OlderThan: 30 * 24 * time.Hour})
	if total != 4196 || freed["app"] != 4196 {
		t.Fatalf("total=%d, want 4196", total)
	}
	mustNotExist(t, oldFile)
	mustNotExist(t, oldDir)
	mustExist(t, freshFile) // ativo: preservado
}

// Sem OlderThan (default), comportamento igual a antes: tudo entra.
func TestNoOlderThanCleansEverything(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/App", 1024)
	setOld(t, filepath.Join(cache, "payload.bin"), time.Hour) // recente
	targets := []Target{{ID: "app", Kind: KindUserCache, Label: "App", Path: "~/Library/Caches/App"}}
	plan, err := PlanWithOpts(context.Background(), targets, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Size != 1024 {
		t.Fatalf("size = %d, want 1024", plan[0].Size)
	}
}

// Com --older-than, a idade de um filho com subpasta ilegível não é
// verificável: fica (regra 8), em vez de ser julgado pela parte legível.
func TestPartialChildIsNotEligibleByAge(t *testing.T) {
	home := newHome(t)
	child := seedCache(t, home, "Library/Caches/App/velho", 100)
	past := time.Now().Add(-60 * 24 * time.Hour)
	os.Chtimes(filepath.Join(child, "payload.bin"), past, past)
	locked := filepath.Join(child, "trancado")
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

// Raiz de target que é symlink: o plano (WalkDir não segue a raiz) media o
// link; a execução (ReadDir segue) apagava o conteúdo do destino.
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
		t.Fatalf("raiz symlinkada deveria ser recusada no plano: %+v", plan[0])
	}
	plan[0].Error = "" // PlanItem forjado: a execução também recusa
	Execute(plan, false, nil)
	mustExist(t, filepath.Join(realDir, "payload.bin"))
}

// Filho symlink: o plano usava a data do LINK, a execução a do destino
// (os.Stat). Preview ≠ ação. Agora os dois usam o próprio link (Lstat).
func TestSymlinkChildAgeUsesTheLinkItself(t *testing.T) {
	home := newHome(t)
	target := seedCache(t, home, "Library/Logs/antigo", 10)
	past := time.Now().Add(-90 * 24 * time.Hour)
	os.Chtimes(filepath.Join(target, "payload.bin"), past, past)
	os.Chtimes(target, past, past)
	root := filepath.Join(home, "Library", "Caches", "App")
	os.MkdirAll(root, 0o755)
	link := filepath.Join(root, "link-recente") // o link é novo; o destino é velho
	os.Symlink(target, link)
	if childEligible(root, link, 30*24*time.Hour) {
		t.Error("link recém-criado não é elegível por idade (o plano o mede pelo próprio link)")
	}
}
