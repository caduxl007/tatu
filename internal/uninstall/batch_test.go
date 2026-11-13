package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cadu/tatu/internal/core"
)

// Batch: dois apps instalados, um rodando (recusado) e um normal.
// O normal executa; o recusado aparece com motivo; total só conta o removido.
func TestPlanMultiBatch(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	fakeApp(t, home, "Finder", "io.cadu.fake-finder", "Finder") // sempre rodando

	pm := PlanMultiOf([]string{"io.cadu.faketool", "io.cadu.fake-finder"}, false)
	if len(pm.Plans) != 2 {
		t.Fatalf("plans = %d, want 2", len(pm.Plans))
	}
	refused, ok := 0, 0
	for _, p := range pm.Plans {
		if p.Refusal != "" {
			refused++
		} else {
			ok++
		}
	}
	if refused != 1 || ok != 1 {
		t.Fatalf("refused=%d ok=%d, want 1/1", refused, ok)
	}
	if pm.TotalBytes <= 0 {
		t.Fatalf("total = %d, deve contar só o app não recusado", pm.TotalBytes)
	}
}

// Sibling guard: duas cópias do mesmo bundle ID instaladas — com
// --with-data, os dados pessoais FICAM (outra cópia usa).
func TestSiblingGuardKeepsSharedData(t *testing.T) {
	home := newHome(t)
	// cópia 1 em ~/Applications
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	// cópia 2 em /Applications fake (override de raiz)
	tmpRoot := t.TempDir()
	app2 := filepath.Join(tmpRoot, "FakeTool.app", "Contents")
	os.MkdirAll(app2, 0o755)
	os.WriteFile(filepath.Join(app2, "Info.plist"), []byte(
		`<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>io.cadu.faketool</string></dict></plist>`), 0o644)

	origRoots := AppsRoots
	AppsRoots = []string{"~/Applications", tmpRoot}
	t.Cleanup(func() { AppsRoots = origRoots })

	prefPath := filepath.Join(home, "Library/Preferences/io.cadu.faketool.plist")
	os.MkdirAll(filepath.Dir(prefPath), 0o755)
	os.WriteFile(prefPath, []byte("pref"), 0o644)

	pm := PlanMultiOf([]string{"io.cadu.faketool"}, true)
	if !pm.SharedData["io.cadu.faketool"] {
		t.Fatal("esperava sibling guard marcar dados como compartilhados")
	}
	if pm.Plans[0].WithData {
		t.Fatal("WithData deve ser desligado quando há outra cópia instalada")
	}
	if _, err := os.Stat(prefPath); err != nil {
		t.Fatalf("pref não deveria ser marcada para remoção: %v", err)
	}
}

// Órfãos: leftover de app desinstalado é achado; de app INSTALADO não;
// prefixo com.apple.* nunca; nome que não parece bundle ID não;
// helper (<app>.ShipIt) e prefixo-de-instalado ficam de fora.
func TestFindOrphans(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool") // instalado

	// órfão legítimo (3 labels)
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.fantasma.app"), 0o755)
	os.WriteFile(filepath.Join(home, "Library/Caches/io.fantasma.app/x"), make([]byte, 100), 0o644)
	// não-órfão: app instalado
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.cadu.faketool"), 0o755)
	// helper do app instalado (updater Squirrel): prefixo guarda
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.cadu.faketool.ShipIt"), 0o755)
	// apple: nunca
	os.MkdirAll(filepath.Join(home, "Library/Caches/com.apple.never"), 0o755)
	// não parece bundle ID (2 labels / nome de app)
	os.MkdirAll(filepath.Join(home, "Library/Caches/Battle.net"), 0o755)
	os.MkdirAll(filepath.Join(home, "Library/Caches/default.store"), 0o755)

	// /System/Apps fake para o conjunto de instalados
	orig := SystemAppsRoots
	SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	os.MkdirAll(SystemAppsRoots[0], 0o755)
	t.Cleanup(func() { SystemAppsRoots = orig })

	orphans := FindOrphans()
	if len(orphans) != 1 {
		paths := make([]string, len(orphans))
		for i, o := range orphans {
			paths[i] = o.Path
		}
		t.Fatalf("orphans = %v, want só io.fantasma.app", paths)
	}
	if orphans[0].Path != filepath.Join(home, "Library/Caches/io.fantasma.app") {
		t.Fatalf("órão errado: %+v", orphans[0])
	}
	if orphans[0].Size != 100 {
		t.Fatalf("size = %d, want 100", orphans[0].Size)
	}
}

// ExecuteOrphans: dry-run não move; real move para a Lixeira.
func TestExecuteOrphans(t *testing.T) {
	home := newHome(t)
	orig := SystemAppsRoots
	SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	os.MkdirAll(SystemAppsRoots[0], 0o755)
	t.Cleanup(func() { SystemAppsRoots = orig })

	ghost := filepath.Join(home, "Library/Caches/io.fantasma.app")
	os.MkdirAll(ghost, 0o755)
	os.WriteFile(filepath.Join(ghost, "x"), make([]byte, 100), 0o644)

	orphans := []Orphan{{Path: ghost, Kind: "cache", Size: 100}}

	log, _ := core.NewOpLog()
	total, errs := ExecuteOrphans(orphans, true, log)
	if total != 100 || len(errs) != 0 {
		t.Fatalf("dry-run: total=%d errs=%v", total, errs)
	}
	if _, err := os.Stat(ghost); err != nil {
		t.Fatal("dry-run não deveria mover nada")
	}

	total, errs = ExecuteOrphans(orphans, false, log)
	if total != 100 || len(errs) != 0 {
		t.Fatalf("real: total=%d errs=%v", total, errs)
	}
	if _, err := os.Stat(ghost); !os.IsNotExist(err) {
		t.Fatal("órão deveria ter ido para a Lixeira")
	}
	if _, err := os.Stat(filepath.Join(home, ".Trash/io.fantasma.app")); err != nil {
		t.Fatalf("órão não está na Lixeira: %v", err)
	}
}
