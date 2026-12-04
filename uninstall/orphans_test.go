package uninstall

import (
	"os"
	"path/filepath"
	"testing"
)

// writePlist writes a minimal Info.plist at any path.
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

// Data of INSTALLED apps showed up as orphans and went to the Trash:
// the inventory only saw Contents/Info.plist of direct children and
// compared bundle IDs case-sensitively (ADR-023).
func TestOrphansNeverIncludeInstalledAppsData(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	noSpotlight(t)
	apps := filepath.Join(home, "Applications")

	// Setapp: app in a subfolder of the roots
	writePlist(t, filepath.Join(apps, "Setapp", "CleanShot X.app", "Contents", "Info.plist"), "pl.maketheweb.cleanshotx-setapp")
	// iOS app on the Mac: no Contents/, Info.plist inside Wrapper/
	writePlist(t, filepath.Join(apps, "Netflix.app", "Wrapper", "Netflix.app", "Info.plist"), "com.netflix.Netflix")
	// installed as dev.zed.Zed; data in dev.zed.zed (only the case differs)
	writePlist(t, filepath.Join(apps, "Zed.app", "Contents", "Info.plist"), "dev.zed.Zed")

	lib := filepath.Join(home, "Library")
	for _, p := range []string{
		"Containers/pl.maketheweb.cleanshotx-setapp/x",
		"Containers/com.netflix.Netflix/x",
		"Application Support/dev.zed.zed/x",
		"Preferences/com.microsoft.office.plist", // shared domain, not an app
		"Caches/io.ghost.app/x",                  // legitimate orphan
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
			t.Errorf("%s belongs to an installed app / is not an app, but was marked orphan", bad)
		}
	}
	if !got["Library/Caches/io.ghost.app"] {
		t.Errorf("legitimate orphan disappeared: %v", got)
	}
}

// Spotlight finds apps outside the roots (another volume, ~/Downloads…).
func TestOrphansConsultSpotlightInventory(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	orig := SpotlightBundleIDs
	SpotlightBundleIDs = func() []string { return []string{"com.example.ExternalDrive"} }
	t.Cleanup(func() { SpotlightBundleIDs = orig })
	seedFile(t, filepath.Join(home, "Library", "Containers", "com.example.externaldrive", "x"), 10)
	if orphanPaths(home)["Library/Containers/com.example.externaldrive"] {
		t.Error("app installed outside the roots (via Spotlight) was marked orphan")
	}
}

// Vendor-shared data (com.raycast.shared) with an app from that vendor
// installed (com.raycast.macos): not an orphan. Vendor prefix only
// serves to REFUSE, never to delete (ADR-010).
func TestOrphansKeepVendorSharedDataOfInstalledVendor(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	fakeApp(t, home, "Raycast", "com.raycast.macos", "Raycast")
	lib := filepath.Join(home, "Library")
	seedFile(t, filepath.Join(lib, "Application Support", "com.raycast.shared", "x"), 10)
	seedFile(t, filepath.Join(lib, "Caches", "com.othervendor.app", "x"), 10)
	got := orphanPaths(home)
	if got["Library/Application Support/com.raycast.shared"] {
		t.Error("shared data of Raycast (installed) marked as orphan")
	}
	if !got["Library/Caches/com.othervendor.app"] {
		t.Error("orphan of a vendor with no installed app should still show up")
	}
}
