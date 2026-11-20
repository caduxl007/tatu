package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateCleanPathAllowsUserCaches(t *testing.T) {
	if err := ValidateCleanPath("~/Library/Caches/com.apple.Safari"); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

func TestValidateCleanPathRejectsSystem(t *testing.T) {
	for _, p := range []string{
		"/System/Library",
		"/Library/Apple/usr/share",
		"/private/var/db/powerlog/foo",
		"/etc",
		"/Users",
		"~/Documents",
	} {
		if err := ValidateCleanPath(p); err == nil {
			t.Fatalf("expected refusal for %q", p)
		}
	}
}

func TestValidateCleanPathRejectsEscape(t *testing.T) {
	// symlink apontando para fora das raízes permitidas
	if err := ValidateCleanPath("~/Library/Caches/../../../System"); err == nil {
		t.Fatal("expected refusal for traversal escape")
	}
}

// Symlink REAL de dentro da allowlist apontando para fora: a validação
// decide pelo destino resolvido —Traversal léxico (../../../) não basta.
func TestValidateCleanPathRealSymlinkEscape(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cache := filepath.Join(home, "Library", "Caches")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "Documents", "secreto")
	os.MkdirAll(outside, 0o755)
	link := filepath.Join(cache, "ponteiro")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlink indisponível")
	}
	if err := ValidateCleanPath(link); err == nil {
		t.Fatal("symlink para fora da allowlist deve ser recusado")
	}
	// o alvo legítimo continua válido
	if err := ValidateCleanPath(cache); err != nil {
		t.Fatalf("cache legítimo recusado: %v", err)
	}
}

// HomeDir injetado valida contra o home injetado, não o do processo.
func TestValidateCleanPathInInjectedHome(t *testing.T) {
	homeA := t.TempDir()
	homeB := t.TempDir()
	cacheA := filepath.Join(homeA, "Library", "Caches", "App")
	os.MkdirAll(cacheA, 0o755)
	if err := ValidateCleanPathIn(homeA, cacheA); err != nil {
		t.Fatalf("sob home injetado deveria validar: %v", err)
	}
	if err := ValidateCleanPathIn(homeB, cacheA); err == nil {
		t.Fatal("fora do home injetado deveria recusar")
	}
}

func TestPathWithinEdges(t *testing.T) {
	cases := []struct {
		p, dir string
		want   bool
	}{
		{"/Users/a", "/", true},
		{"/Users/a/b", "/Users/a", true},
		{"/Users/a", "/Users/a", true},
		{"/Users/ab", "/Users/a", false}, // prefixo sem separador não conta
		{"/USERS/A/x", "/Users/a", true}, // caixa diferente
		{"/Users", "/Users/a", false},
		{"/nao/existe/x", "/nao/existe", true},
	}
	for _, c := range cases {
		if got := PathWithin(c.p, c.dir); got != c.want {
			t.Errorf("PathWithin(%q, %q) = %v, want %v", c.p, c.dir, got, c.want)
		}
	}
}

// HOME "/" (ou relativo, ou ausente com cwd "/") transformava a allowlist
// em /Library/* do SISTEMA. Home inseguro = recusa tudo (fail-closed).
func TestUnsafeHomeRefusesEverything(t *testing.T) {
	for _, home := range []string{"/", "relativo", "/nao/existe/home"} {
		if err := ValidateCleanPathIn(home, "/Library/Caches/com.foo"); err == nil {
			t.Errorf("home %q: /Library/Caches do sistema aceito", home)
		}
		if err := ValidateCleanPathIn(home, "~/Library/Caches/com.foo"); err == nil {
			t.Errorf("home %q: ~/Library/Caches aceito", home)
		}
	}
	t.Setenv("HOME", "")
	if err := ValidateCleanPath("~/Library/Caches/com.foo"); err == nil {
		t.Error("HOME ausente: caminho aceito")
	}
	if err := ValidatePurgeRoot("/Users/x/www"); err == nil {
		t.Error("HOME ausente: raiz de purge aceita")
	}
}

// Defesa em profundidade: o funil recusa o diretório do próprio oplog.
func TestFunnelRefusesOwnOplogDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := OpLogDir("")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "operations.log"), []byte("{}\n"), 0o600)
	if err := RemoveCleanPathIn("", dir); err == nil {
		t.Error("RemoveCleanPathIn apagou o diretório do operations.log")
	}
	if _, err := TrashCleanPathIn("", dir); err == nil {
		t.Error("TrashCleanPathIn moveu o diretório do operations.log")
	}
	if _, err := os.Stat(filepath.Join(dir, "operations.log")); err != nil {
		t.Fatal("operations.log sumiu")
	}
}

// RemoveCleanPathIn validava o caminho EXPANDIDO (~ → home) mas apagava a
// string crua: "~/Library/Caches/X" apagava ./~/Library/Caches/X do cwd.
func TestFunnelRemovesExactlyWhatItValidated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	orig, _ := os.Getwd()
	os.Chdir(cwd)
	t.Cleanup(func() { os.Chdir(orig) })
	decoy := filepath.Join(cwd, "~", "Library", "Caches", "X")
	os.MkdirAll(decoy, 0o755)
	real := filepath.Join(home, "Library", "Caches", "X")
	os.MkdirAll(real, 0o755)

	if err := RemoveCleanPathIn("", "~/Library/Caches/X"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(decoy); err != nil {
		t.Error("apagou o caminho relativo do cwd em vez do validado")
	}
	if _, err := os.Stat(real); err == nil {
		t.Error("o caminho validado deveria ter sido removido")
	}
	if err := RemoveCleanPathIn("", "Library/Caches/X"); err == nil {
		t.Error("caminho relativo deveria ser recusado")
	}
}

// Raiz permitida que é symlink (~/Library/Logs -> ~) alargava a allowlist:
// o target user-logs limparia o home inteiro.
func TestSymlinkedAllowedRootIsRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, "Library"), 0o755)
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	os.Symlink(home, filepath.Join(home, "Library", "Logs"))
	if err := ValidateCleanPath("~/Library/Logs/Documents"); err == nil {
		t.Error("raiz permitida symlinkada não pode validar nada")
	}
	if err := ValidateCleanPath("~/Library/Logs"); err == nil {
		t.Error("raiz permitida symlinkada não pode validar a si mesma")
	}
}
