package clean

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/caduxl007/tatu/core"
)

func writeWhitelist(t *testing.T, content string) {
	t.Helper()
	p := WhitelistPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(p) })
}

// Whitelist protegendo o target exato: plano marca, execução é no-op,
// arquivo intacto e oplog registra kept/whitelist.
func TestWhitelistProtectsExactTarget(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/Precious", 4096)
	writeWhitelist(t, "~/Library/Caches/Precious\n")

	log, _ := core.NewOpLog()
	plan, err := Plan([]Target{{ID: "precious", Kind: KindUserCache, Label: "Precious", Path: "~/Library/Caches/Precious"}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatal("expected item to be whitelisted")
	}

	total, freed := Execute(plan, false, log)
	if total != 0 || freed["precious"] != 0 {
		t.Fatalf("whitelisted target executed: total=%d", total)
	}
	mustExist(t, filepath.Join(cache, "payload.bin"))

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Reason != "whitelist" || recs[0].Action != "kept" {
		t.Fatalf("expected kept/whitelist record, got %+v", recs)
	}
}

// Whitelist DENTRO do target (subdiretório) também protege o target
// inteiro: não existe limpeza parcial v1 — errar para não deletar.
func TestWhitelistInsideTargetProtectsWhole(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/BigApp/keep", 4096)
	writeWhitelist(t, "~/Library/Caches/BigApp/keep\n")

	plan, err := Plan([]Target{{ID: "bigapp", Kind: KindUserCache, Label: "BigApp", Path: "~/Library/Caches/BigApp"}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatal("expected overlap with nested whitelist entry to protect target")
	}
}

// Whitelist mais ampla que o target (raiz) protege tudo sob ela.
func TestWhitelistRootProtectsNested(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "~/Library/Caches\n")

	plan, err := Plan(DefaultTargets())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range plan {
		if it.Target.Path == "~/Library/Caches" && !it.Whitelisted {
			t.Fatal("expected ~/Library/Caches whitelisted")
		}
	}
}

// Fail-closed: whitelist existente mas ilegível = Plan retorna erro.
func TestUnreadableWhitelistFailsClosed(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "~/Library/Caches/X\n")
	if err := os.Chmod(WhitelistPath(), 0o000); err != nil {
		t.Skip("cannot chmod (running as root?)")
	}
	t.Cleanup(func() { os.Chmod(WhitelistPath(), 0o644) })

	if _, err := Plan(DefaultTargets()); err == nil {
		t.Fatal("expected Plan to fail-closed on unreadable whitelist")
	}
}

// Linha inválida no arquivo também é fail-closed.
func TestMalformedWhitelistFailsClosed(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "caminho-relativo-invalido\n")
	if _, err := Plan(DefaultTargets()); err == nil {
		t.Fatal("expected Plan to fail-closed on malformed whitelist")
	}
}

// Arquivo ausente = lista vazia, sem erro (comportamento padrão).
func TestMissingWhitelistIsEmpty(t *testing.T) {
	newHome(t)
	wl, err := LoadWhitelist()
	if err != nil || len(wl.Entries) != 0 {
		t.Fatalf("expected empty whitelist, got %v (%v)", wl, err)
	}
}

// Comentários e linhas em branco são ignorados.
func TestWhitelistComments(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "# protegido à pedido\n\n~/Library/Caches/Precious\n# fim\n")
	wl, err := LoadWhitelist()
	if err != nil {
		t.Fatal(err)
	}
	if len(wl.Entries) != 1 || wl.Entries[0] != "~/Library/Caches/Precious" {
		t.Fatalf("expected single entry, got %v", wl)
	}
}

// Whitelist é sagrada (regra 11): `~/Library/Caches/yarn` protege a pasta
// real `Yarn` — mesma pasta no APFS. A comparação era de string e o Yarn
// era apagado.
func TestWhitelistMatchesIgnoringLetterCase(t *testing.T) {
	home := newHome(t)
	yarn := seedCache(t, home, "Library/Caches/Yarn", 100)
	wl := filepath.Join(home, "wl")
	os.WriteFile(wl, []byte("~/Library/Caches/yarn\n"), 0o644)
	targets := []Target{{ID: "yarn-cache", Kind: KindDevCache, Label: "Yarn", Path: "~/Library/Caches/Yarn"}}
	opts := Options{WhitelistPath: wl}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatalf("Yarn deveria estar protegido pela entrada 'yarn': %+v", plan[0])
	}
	ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	mustExist(t, filepath.Join(yarn, "payload.bin"))
}
