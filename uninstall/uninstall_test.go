package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caduxl007/tatu/core"
)

// fakeApp creates a minimal .app bundle with a valid XML Info.plist.
func fakeApp(t *testing.T, home, name, bundleID, executable string) string {
	t.Helper()
	appPath := filepath.Join(home, "Applications", name+".app", "Contents")
	if err := os.MkdirAll(appPath, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>` + bundleID + `</string>
	<key>CFBundleExecutable</key><string>` + executable + `</string>
	<key>CFBundleName</key><string>` + name + `</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(appPath, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, "Applications", name+".app")
}

func newHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Hermetic: only the temporary HOME's ~/Applications.
	origRoots := AppsRoots
	AppsRoots = []string{"~/Applications"}
	t.Cleanup(func() { AppsRoots = origRoots })
	return home
}

func seedFile(t *testing.T, path string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListAppsFindsFake(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	apps := ListApps()
	if len(apps) != 1 {
		t.Fatalf("ListApps = %d apps, want 1", len(apps))
	}
	if apps[0].BundleID != "io.cadu.faketool" || apps[0].Name != "FakeTool" {
		t.Fatalf("app read wrongly: %+v", apps[0])
	}
}

// An app WITHOUT an Info.plist is not listed: without bundle evidence, no uninstall.
func TestListAppsSkipsBundleless(t *testing.T) {
	home := newHome(t)
	p := filepath.Join(home, "Applications", "Broken.app", "Contents")
	os.MkdirAll(p, 0o755)
	if apps := ListApps(); len(apps) != 0 {
		t.Fatalf("ListApps = %d, want 0 for an app without Info.plist", len(apps))
	}
}

// Leftovers tied by exact bundle ID are found; neighbors with a similar
// prefix are NOT (vendor-prefix never matches).
func TestLeftoversExactEvidenceOnly(t *testing.T) {
	home := newHome(t)
	app := fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")

	seedFile(t, filepath.Join(home, "Library/Caches/io.cadu.faketool/blob"), 100)
	seedFile(t, filepath.Join(home, "Library/Caches/io.cadu.faketool.beta/blob"), 100)
	seedFile(t, filepath.Join(home, "Library/Preferences/io.cadu.faketool.plist"), 10)
	seedFile(t, filepath.Join(home, "Library/Preferences/io.cadu.faketool.helper.plist"), 10)
	seedFile(t, filepath.Join(home, "Library/Application Support/FakeTool/db"), 500)

	plan, err := PlanUninstall("io.cadu.faketool", true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, lo := range plan.Leftovers {
		got[lo.Path] = true
	}
	for _, want := range []string{
		filepath.Join(home, "Library/Caches/io.cadu.faketool"),
		filepath.Join(home, "Library/Preferences/io.cadu.faketool.plist"),
		filepath.Join(home, "Library/Application Support/FakeTool"),
	} {
		if !got[want] {
			t.Errorf("missing leftover: %s", want)
		}
	}
	for _, not := range []string{
		filepath.Join(home, "Library/Caches/io.cadu.faketool.beta"),
		filepath.Join(home, "Library/Preferences/io.cadu.faketool.helper.plist"),
	} {
		if got[not] {
			t.Errorf("prefix leftover should NOT match: %s", not)
		}
	}
	_ = app
}

// Nonexistent bundle ID: clear error, no plan.
func TestPlanUninstallUnknownBundle(t *testing.T) {
	newHome(t)
	if _, err := PlanUninstall("io.does.not.exist", false); err == nil {
		t.Fatal("expected error for unknown bundle")
	}
}

// Dry-run moves nothing; a real run moves the bundle to the Trash and
// preserves personal data without --with-data.
func TestExecuteDryRunAndDefaultKeepsData(t *testing.T) {
	home := newHome(t)
	appPath := fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	dataPath := filepath.Join(home, "Library/Application Support/FakeTool/db")
	seedFile(t, dataPath, 500)

	log, _ := core.NewOpLog()
	plan, err := PlanUninstall("io.cadu.faketool", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(plan, true, log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(appPath); err != nil {
		t.Fatalf("dry-run should not move the bundle: %v", err)
	}

	if _, err := Execute(plan, false, log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(appPath); !os.IsNotExist(err) {
		t.Fatal("bundle should have gone to the Trash")
	}
	if _, err := os.Stat(filepath.Join(home, ".Trash", "FakeTool.app")); err != nil {
		t.Fatalf("bundle is not in the Trash: %v", err)
	}
	if _, err := os.Stat(dataPath); err != nil {
		t.Fatalf("personal data should be kept without --with-data: %v", err)
	}
}

// With --with-data, leftovers go to the Trash (recoverable).
func TestExecuteWithDataTrashesLeftovers(t *testing.T) {
	home := newHome(t)
	fakeApp(t, home, "FakeTool", "io.cadu.faketool", "FakeTool")
	prefPath := filepath.Join(home, "Library/Preferences/io.cadu.faketool.plist")
	seedFile(t, prefPath, 10)

	log, _ := core.NewOpLog()
	plan, err := PlanUninstall("io.cadu.faketool", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(plan, false, log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prefPath); !os.IsNotExist(err) {
		t.Fatal("pref should have been removed")
	}
	if _, err := os.Stat(filepath.Join(home, ".Trash/io.cadu.faketool.plist")); err != nil {
		t.Fatalf("pref is not in the Trash: %v", err)
	}
}

// Running app: the plan refuses and Execute fails without moving anything.
func TestRunningAppRefused(t *testing.T) {
	home := newHome(t)
	appPath := fakeApp(t, home, "Finder", "io.cadu.fake-finder", "Finder") // Finder is always running
	plan, err := PlanUninstall("io.cadu.fake-finder", false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Refusal == "" {
		t.Fatal("expected refusal for running app")
	}
	log, _ := core.NewOpLog()
	if _, err := Execute(plan, false, log); err == nil {
		t.Fatal("Execute should fail for refused plan")
	}
	if _, err := os.Stat(appPath); err != nil {
		t.Fatalf("bundle should not be touched after refusal: %v", err)
	}
}
