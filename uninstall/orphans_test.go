package uninstall

import (
	"os"
	"path/filepath"
	"testing"
)

// writePlist grava um Info.plist mínimo em qualquer caminho.
func writePlist(t *testing.T, path, bundleID string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + bundleID + `</string></dict></plist>`
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
}

func noSpotlight(t *testing.T) {
	t.Helper()
	orig := SpotlightBundleIDs
	SpotlightBundleIDs = func() []string { return nil }
	t.Cleanup(func() { SpotlightBundleIDs = orig })
}

func orphanPaths(home string) map[string]bool {
	out := map[string]bool{}
	for _, o := range FindOrphans() {
		rel, _ := filepath.Rel(home, o.Path)
		out[rel] = true
	}
	return out
}

// Dados de apps INSTALADOS apareciam como órfãos e iam para a Lixeira:
// inventário só via Contents/Info.plist de filhos diretos e comparação de
// bundle ID com caixa (ADR-023).
func TestOrphansNeverIncludeInstalledAppsData(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	noSpotlight(t)
	apps := filepath.Join(home, "Applications")

	// Setapp: app numa subpasta das raízes
	writePlist(t, filepath.Join(apps, "Setapp", "CleanShot X.app", "Contents", "Info.plist"), "pl.maketheweb.cleanshotx-setapp")
	// app de iOS no Mac: sem Contents/, Info.plist dentro de Wrapper/
	writePlist(t, filepath.Join(apps, "Netflix.app", "Wrapper", "Netflix.app", "Info.plist"), "com.netflix.Netflix")
	// instalado como dev.zed.Zed; dados em dev.zed.zed (só a caixa muda)
	writePlist(t, filepath.Join(apps, "Zed.app", "Contents", "Info.plist"), "dev.zed.Zed")

	lib := filepath.Join(home, "Library")
	for _, p := range []string{
		"Containers/pl.maketheweb.cleanshotx-setapp/x",
		"Containers/com.netflix.Netflix/x",
		"Application Support/dev.zed.zed/x",
		"Preferences/com.microsoft.office.plist", // domínio compartilhado, não é app
		"Caches/io.fantasma.app/x",               // órfão legítimo
	} {
		seedFile(t, filepath.Join(lib, p), 10)
	}

	got := orphanPaths(home)
	for _, bad := range []string{
		"Library/Containers/pl.maketheweb.cleanshotx-setapp",
		"Library/Containers/com.netflix.Netflix",
		"Library/Application Support/dev.zed.zed",
		"Library/Preferences/com.microsoft.office.plist",
	} {
		if got[bad] {
			t.Errorf("%s pertence a app instalado / não é app, mas foi marcado órfão", bad)
		}
	}
	if !got["Library/Caches/io.fantasma.app"] {
		t.Errorf("órfão legítimo sumiu: %v", got)
	}
}

// Spotlight acha apps fora das raízes (outro volume, ~/Downloads…).
func TestOrphansConsultSpotlightInventory(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	orig := SpotlightBundleIDs
	SpotlightBundleIDs = func() []string { return []string{"com.exemplo.ExternalDrive"} }
	t.Cleanup(func() { SpotlightBundleIDs = orig })
	seedFile(t, filepath.Join(home, "Library", "Containers", "com.exemplo.externaldrive", "x"), 10)
	if orphanPaths(home)["Library/Containers/com.exemplo.externaldrive"] {
		t.Error("app instalado fora das raízes (via Spotlight) foi marcado órfão")
	}
}

// Dado compartilhado do fabricante (com.raycast.shared) com um app dele
// instalado (com.raycast.macos): não é órfão. Prefixo de fabricante só
// serve para RECUSAR, nunca para apagar (ADR-010).
func TestOrphansKeepVendorSharedDataOfInstalledVendor(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	fakeApp(t, home, "Raycast", "com.raycast.macos", "Raycast")
	lib := filepath.Join(home, "Library")
	seedFile(t, filepath.Join(lib, "Application Support", "com.raycast.shared", "x"), 10)
	seedFile(t, filepath.Join(lib, "Caches", "com.outrofabricante.app", "x"), 10)
	got := orphanPaths(home)
	if got["Library/Application Support/com.raycast.shared"] {
		t.Error("dado compartilhado do Raycast (instalado) marcado como órfão")
	}
	if !got["Library/Caches/com.outrofabricante.app"] {
		t.Error("órfão de fabricante sem app instalado deveria continuar aparecendo")
	}
}
