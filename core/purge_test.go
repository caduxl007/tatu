package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// purgeHome cria $HOME em <tmp>/home: o pai do home ainda é diretório
// temporário do próprio teste (nunca algo real), mesmo se a guarda falhar.
func purgeHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	return home
}

func mkdirWithFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeRemoveRemovesProjectArtifact(t *testing.T) {
	home := purgeHome(t)
	nm := filepath.Join(home, "www", "app", "node_modules")
	mkdirWithFile(t, nm)
	if err := PurgeRemove(nm, 1, nil); err != nil {
		t.Fatalf("artifact legítimo deveria ser removido: %v", err)
	}
	if _, err := os.Stat(nm); !os.IsNotExist(err) {
		t.Fatal("node_modules deveria ter sumido")
	}
}

// O funil do purge apaga PERMANENTEMENTE e fica fora da allowlist do
// clean: ele mesmo precisa recusar tudo que não é artifact de projeto,
// não importa quem chamou (ADR-016).
func TestPurgeRemoveRefusesNonArtifacts(t *testing.T) {
	home := purgeHome(t)
	docs := filepath.Join(home, "Documents")
	mkdirWithFile(t, docs)
	libArtifact := filepath.Join(home, "Library", "Application Support", "App", "build")
	mkdirWithFile(t, libArtifact)
	src := filepath.Join(home, "www", "app", "src")
	mkdirWithFile(t, src)
	// symlink com nome de artifact apontando para dado do usuário
	link := filepath.Join(home, "www", "app", "node_modules")
	if err := os.Symlink(docs, link); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{
		docs,
		home,
		filepath.Dir(home),
		libArtifact,
		src,
		link,
		filepath.Join("www", "app", "dist"),
		filepath.Join(home, "www", "..", "Documents"),
	} {
		if err := PurgeRemove(p, 0, nil); err == nil {
			t.Errorf("PurgeRemove(%q) deveria recusar", p)
		}
	}
	for _, p := range []string{docs, libArtifact, src, link, filepath.Join(docs, "f")} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s deveria continuar no lugar: %v", p, err)
		}
	}
}

func TestValidatePurgeRoot(t *testing.T) {
	home := purgeHome(t)
	for _, ok := range []string{
		filepath.Join(home, "www"),
		filepath.Join(home, "code", "clients"),
		"/Volumes/Projetos/code", // subpasta de volume externo
	} {
		if err := ValidatePurgeRoot(ok); err != nil {
			t.Errorf("raiz %q deveria ser aceita: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"",
		"/",
		"www",
		home,
		filepath.Dir(home),
		filepath.Join(home, "Library"),
		filepath.Join(home, "Library", "Application Support"),
		filepath.Join(home, "www", "..", "Library"),
		"/System/Library",
	} {
		if err := ValidatePurgeRoot(bad); err == nil {
			t.Errorf("raiz %q deveria ser recusada", bad)
		}
	}
}

// APFS não diferencia maiúsculas: `~/library/...` é ~/Library, mas a
// comparação era de string — o funil apagava PERMANENTEMENTE o que a grafia
// canônica recusa, e uma raiz com o home em outra caixa varria ~/Library.
func TestPurgeGuardsIgnoreLetterCase(t *testing.T) {
	home := purgeHome(t)
	real := filepath.Join(home, "Library", "Application Support", "App", "build")
	mkdirWithFile(t, real)
	variant := filepath.Join(home, "library", "application support", "App", "build")
	if err := PurgeRemove(variant, 0, nil); err == nil {
		t.Error("PurgeRemove aceitou ~/library/... (mesma pasta que ~/Library)")
	}
	if _, err := os.Stat(filepath.Join(real, "f")); err != nil {
		t.Fatalf("dado de app apagado via grafia alternativa: %v", err)
	}
	upperHome := filepath.Join(filepath.Dir(home), "HOME")
	for _, root := range []string{"~/LIBRARY", "~/library/Application Support", upperHome} {
		if err := ValidatePurgeRoot(root); err == nil {
			t.Errorf("ValidatePurgeRoot(%q) deveria recusar (é ~/Library ou o home)", root)
		}
	}
	if err := ValidatePurgeRoot(filepath.Join(upperHome, "www")); err != nil {
		t.Errorf("subpasta do home em outra caixa é raiz legítima: %v", err)
	}
}

// Raiz de purge era blocklist: /Applications (node_modules dentro de apps
// Electron), /opt/homebrew (pacotes globais), ~/Documents (dado autoral com
// build/dist) eram aceitos. Agora é allowlist (ADR-025).
func TestPurgeRootsAreAnAllowlist(t *testing.T) {
	home := purgeHome(t)
	for _, bad := range []string{
		"/Applications", "/opt/homebrew", "/usr/local", "/Users/Shared", "/private/etc",
		"~/Documents", "~/Desktop", "~/Downloads", "~/Pictures", "~/Applications",
		"/Volumes/Externo", // raiz do volume inteiro
		filepath.Join(home, "www", "Ferramenta.app", "Contents"),
	} {
		if err := ValidatePurgeRoot(bad); err == nil {
			t.Errorf("raiz %q deveria ser recusada", bad)
		}
	}
	for _, ok := range []string{"~/www", "~/Documents/code", "/Volumes/Externo/projetos"} {
		if err := ValidatePurgeRoot(ok); err != nil {
			t.Errorf("raiz %q deveria ser aceita: %v", ok, err)
		}
	}
}

// O funil exige o mesmo para cada artifact: fora do home/volume externo ou
// dentro de um .app é recusado, venha de onde vier o caminho.
func TestPurgeRemoveRefusesOutsideAllowedAreas(t *testing.T) {
	home := purgeHome(t)
	inApp := filepath.Join(home, "www", "Ferramenta.app", "Contents", "Resources", "node_modules")
	mkdirWithFile(t, inApp)
	outside := filepath.Join(filepath.Dir(home), "fora", "node_modules")
	mkdirWithFile(t, outside)
	for _, p := range []string{inApp, outside} {
		if err := PurgeRemove(p, 0, nil); err == nil {
			t.Errorf("PurgeRemove(%q) deveria recusar", p)
		}
		if _, err := os.Stat(filepath.Join(p, "f")); err != nil {
			t.Errorf("%s apagado: %v", p, err)
		}
	}
}

// Exclusão interrompida no meio (subpasta trancada) apagava parte e o
// oplog dizia "mantido". Agora: registro "partial" e erro identificável.
func TestPurgeRemoveLogsPartialRemoval(t *testing.T) {
	home := purgeHome(t)
	nm := filepath.Join(home, "www", "app", "node_modules")
	mkdirWithFile(t, nm)
	locked := filepath.Join(nm, "trancado")
	mkdirWithFile(t, locked)
	os.Chmod(locked, 0o500) // lista, mas não deixa apagar dentro
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	log, _ := NewOpLogAt(filepath.Join(home, "ops.log"))

	err := PurgeRemove(nm, 10, log)
	if !errors.Is(err, ErrPartialRemoval) {
		t.Fatalf("err = %v, want ErrPartialRemoval", err)
	}
	recs, _ := log.Read()
	if len(recs) != 1 || recs[0].Action != "partial" {
		t.Fatalf("oplog deveria registrar a remoção parcial: %+v", recs)
	}
}

// Regra 9: falha de log avisa, não silencia.
func TestOpLogRemembersAppendFailure(t *testing.T) {
	dir := t.TempDir()
	log, _ := NewOpLogAt(filepath.Join(dir, "ops.log"))
	os.Mkdir(filepath.Join(dir, "ops.log"), 0o755) // escrever vai falhar
	log.Append(OpRecord{Mode: ModeDryRun, Path: "/x"})
	if log.Err() == nil {
		t.Fatal("falha de escrita no oplog não ficou registrada")
	}
}
