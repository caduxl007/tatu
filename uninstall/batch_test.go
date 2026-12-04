package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// Batch: two installed apps, one running (refused) and one normal.
// The normal one executes; the refused one shows up with a reason; the total counts only what is removed.
func TestPlanMultiBatch(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	fakeApp(t, home, "Finder", "io.cadu.fake-finder", "Finder") // always running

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
		t.Fatalf("total = %d, should count only the non-refused app", pm.TotalBytes)
	}
}

// Sibling guard: two copies of the same bundle ID installed — with
// --with-data, personal data STAYS (the other copy uses it).
func TestSiblingGuardKeepsSharedData(t *testing.T) {
	home := newHome(t)
	// copy 1 in ~/Applications
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	// copy 2 in a fake /Applications (root override)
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
		t.Fatal("expected the sibling guard to mark data as shared")
	}
	if pm.Plans[0].WithData {
		t.Fatal("WithData must be turned off when another copy is installed")
	}
	if _, err := os.Stat(prefPath); err != nil {
		t.Fatalf("pref should not be marked for removal: %v", err)
	}
}

// Orphans: a leftover of an uninstalled app is found; one of an INSTALLED app is not;
// com.apple.* prefix never; a name that doesn't look like a bundle ID no;
// helper (<app>.ShipIt) and installed-prefix are left out.
func TestFindOrphans(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool") // installed

	// legitimate orphan (3 labels)
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.ghost.app"), 0o755)
	os.WriteFile(filepath.Join(home, "Library/Caches/io.ghost.app/x"), make([]byte, 100), 0o644)
	// not an orphan: installed app
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.cadu.faketool"), 0o755)
	// helper of the installed app (Squirrel updater): prefix guard
	os.MkdirAll(filepath.Join(home, "Library/Caches/io.cadu.faketool.ShipIt"), 0o755)
	// apple: never
	os.MkdirAll(filepath.Join(home, "Library/Caches/com.apple.never"), 0o755)
	// doesn't look like a bundle ID (2 labels / app name)
	os.MkdirAll(filepath.Join(home, "Library/Caches/Battle.net"), 0o755)
	os.MkdirAll(filepath.Join(home, "Library/Caches/default.store"), 0o755)

	// fake /System/Apps for the installed set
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
		t.Fatalf("orphans = %v, want only io.ghost.app", paths)
	}
	if orphans[0].Path != filepath.Join(home, "Library/Caches/io.ghost.app") {
		t.Fatalf("wrong orphan: %+v", orphans[0])
	}
	if orphans[0].Size != 100 {
		t.Fatalf("size = %d, want 100", orphans[0].Size)
	}
}

// ExecuteOrphans: dry-run does not move; a real run moves to the Trash.
func TestExecuteOrphans(t *testing.T) {
	home := newHome(t)
	orig := SystemAppsRoots
	SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	os.MkdirAll(SystemAppsRoots[0], 0o755)
	t.Cleanup(func() { SystemAppsRoots = orig })

	ghost := filepath.Join(home, "Library/Caches/io.ghost.app")
	os.MkdirAll(ghost, 0o755)
	os.WriteFile(filepath.Join(ghost, "x"), make([]byte, 100), 0o644)

	orphans := []Orphan{{Path: ghost, Kind: "cache", Size: 100}}

	log, _ := core.NewOpLog()
	total, errs := ExecuteOrphans(orphans, true, log)
	if total != 100 || len(errs) != 0 {
		t.Fatalf("dry-run: total=%d errs=%v", total, errs)
	}
	if _, err := os.Stat(ghost); err != nil {
		t.Fatal("dry-run should not move anything")
	}

	total, errs = ExecuteOrphans(orphans, false, log)
	if total != 100 || len(errs) != 0 {
		t.Fatalf("real: total=%d errs=%v", total, errs)
	}
	if _, err := os.Stat(ghost); !os.IsNotExist(err) {
		t.Fatal("orphan should have gone to the Trash")
	}
	if _, err := os.Stat(filepath.Join(home, ".Trash/io.ghost.app")); err != nil {
		t.Fatalf("orphan is not in the Trash: %v", err)
	}
}
