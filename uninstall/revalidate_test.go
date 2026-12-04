package uninstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The app may have been opened between the plan and the confirmation (the
// interactive picker and the YES prompt take seconds or minutes). Execute
// rechecks the running state at the action boundary — the plan is a stale snapshot.
func TestExecuteRefusesAppStartedAfterPlan(t *testing.T) {
	home := newHome(t)
	// "Finder" is always running on macOS: simulates the app opened later.
	appDir := fakeApp(t, home, "Finder", "io.cadu.fake-finder", "Finder")
	plan, err := PlanUninstall("io.cadu.fake-finder", false)
	if err != nil {
		t.Fatal(err)
	}
	// stale plan: at plan time the app was NOT running
	plan.Refusal = ""
	plan.App.Running = false

	if _, err := Execute(plan, false, nil); err == nil {
		t.Fatal("Execute should refuse an app that is running at action time")
	}
	assertExists(t, appDir)
}

func withFakeSystemApps(t *testing.T, home string) {
	t.Helper()
	orig := SystemAppsRoots
	SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	os.MkdirAll(SystemAppsRoots[0], 0o755)
	t.Cleanup(func() { SystemAppsRoots = orig })
}

// Orphan is public (library): ExecuteOrphans revalidates with the SAME predicate as
// FindOrphans, and only moves a direct child of an orphan root.
func TestExecuteOrphansRefusesHandCrafted(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	docs := filepath.Join(home, "Documents")
	seedFile(t, filepath.Join(docs, "thesis.docx"), 10)
	apple := filepath.Join(home, "Library", "Caches", "com.apple.never")
	seedFile(t, filepath.Join(apple, "x"), 10)
	nested := filepath.Join(home, "Library", "Caches", "io.ghost.app", "sub.dir.x")
	seedFile(t, filepath.Join(nested, "x"), 10)
	helper := filepath.Join(home, "Library", "Caches", "io.ghost.app.ShipIt")
	seedFile(t, filepath.Join(helper, "x"), 10)

	for _, p := range []string{
		docs,
		filepath.Join(home, "Library", "Caches"),
		filepath.Join(home, "Library", "Caches", "..", "..", "Documents"),
		apple,
		nested,
		helper,
	} {
		total, errs := ExecuteOrphans([]Orphan{{Path: p, Kind: "cache", Size: 10}}, false, nil)
		if len(errs) != 1 || total != 0 {
			t.Fatalf("forged orphan %q should be refused: total=%d errs=%v", p, total, errs)
		}
	}
	assertExists(t, docs)
	assertExists(t, apple)
	assertExists(t, nested)
	assertExists(t, helper)
}

// An orphan that has an owner again (app reinstalled between the preview and the action)
// stays — including in dry-run, which must predict the action exactly.
func TestExecuteOrphansSkipsReinstalledApp(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	ghost := filepath.Join(home, "Library", "Caches", "io.ghost.app")
	seedFile(t, filepath.Join(ghost, "x"), 100)
	orphans := FindOrphans()
	if len(orphans) != 1 {
		t.Fatalf("orphans = %+v, want 1", orphans)
	}

	fakeApp(t, home, "Fantasma", "io.ghost.app", "Fantasma") // reinstalled

	for _, dry := range []bool{true, false} {
		total, errs := ExecuteOrphans(orphans, dry, nil)
		if total != 0 || len(errs) != 1 {
			t.Fatalf("dry=%v: reinstalled orphan should stay: total=%d errs=%v", dry, total, errs)
		}
	}
	assertExists(t, ghost)
}

// Leftovers derive from the plan's BundleID/Name: a plan with one app's
// bundle and ANOTHER app's ID would take the other's data.
func TestExecuteRefusesPlanNotMatchingBundle(t *testing.T) {
	home := newHome(t)
	appDir := fakeApp(t, home, "Good", "io.cadu.good", "Good")
	victim := filepath.Join(home, "Library", "Caches", "io.cadu.victim")
	seedFile(t, filepath.Join(victim, "x"), 10)
	plan, err := PlanUninstall("io.cadu.good", true)
	if err != nil {
		t.Fatal(err)
	}
	plan.App.BundleID = "io.cadu.victim"
	plan.Leftovers = []Leftover{{Path: victim, Kind: LeftoverCache, Evidence: "bundle-id"}}
	if _, err := Execute(plan, false, nil); err == nil {
		t.Fatal("plan with a swapped bundle ID should be refused")
	}
	assertExists(t, appDir)
	assertExists(t, victim)
}

func withProcesses(t *testing.T, paths []string, err error) {
	t.Helper()
	orig := ProcessPaths
	ProcessPaths = func() ([]string, error) { return paths, err }
	t.Cleanup(func() { ProcessPaths = orig })
}

// Running-app detection failed OPEN: a helper/login item running from
// inside the bundle didn't count, a plist without CFBundleExecutable skipped
// the check, and `ps` failing = "nothing running".
func TestRunningDetectionFailsClosed(t *testing.T) {
	home := newHome(t)
	app := fakeApp(t, home, "Tool", "io.cadu.tool", "Tool")
	helper := filepath.Join(app, "Contents", "Library", "LoginItems", "Helper.app", "Contents", "MacOS", "Helper")
	noExec := filepath.Join(home, "Applications", "Bare.app")
	writePlist(t, filepath.Join(noExec, "Contents", "Info.plist"), "io.cadu.bare")

	cases := []struct {
		name, id string
		procs    []string
		err      error
	}{
		{"helper inside the bundle", "io.cadu.tool", []string{"/sbin/launchd", helper}, nil},
		{"no CFBundleExecutable, bundle process", "io.cadu.bare", []string{filepath.Join(noExec, "Contents", "MacOS", "Bare")}, nil},
		{"ps failed", "io.cadu.tool", nil, errors.New("ps unavailable")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withProcesses(t, c.procs, c.err)
			plan, err := PlanUninstall(c.id, false)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatal("should refuse: app running or not verifiable")
			}
			plan.Refusal = "" // old/forged plan: the action boundary checks too
			if _, err := Execute(plan, false, nil); err == nil {
				t.Fatal("Execute should refuse")
			}
			assertExists(t, plan.App.Path)
		})
	}
	withProcesses(t, []string{"/sbin/launchd"}, nil)
	if plan, _ := PlanUninstall("io.cadu.tool", false); plan.Refusal != "" {
		t.Fatalf("nothing from the bundle running: should not refuse (%s)", plan.Refusal)
	}
}

// ADR-013 promises the sibling guard on EVERY --with-data; the single-app
// path (--bundle) didn't have it.
func TestSingleUninstallHasSiblingGuard(t *testing.T) {
	home := newHome(t)
	withProcesses(t, nil, nil)
	fakeApp(t, home, "Dup", "io.cadu.dup", "Dup")
	other := t.TempDir()
	writePlist(t, filepath.Join(other, "Dup.app", "Contents", "Info.plist"), "io.cadu.dup")
	orig := AppsRoots
	AppsRoots = []string{"~/Applications", other}
	t.Cleanup(func() { AppsRoots = orig })
	plan, err := PlanUninstall("io.cadu.dup", true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.WithData {
		t.Fatal("another copy installed: personal data must stay")
	}
}
