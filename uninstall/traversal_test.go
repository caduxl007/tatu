package uninstall

import (
	"os"
	"path/filepath"
	"testing"
)

// The bundle ID and app name come from the app's own data (Info.plist and
// the .app file name). They became a path without validation: a
// CFBundleIdentifier "../../Documents" made `uninstall --with-data` send the
// whole ~/Documents to the Trash (ADR-015).

func assertExists(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("%s should still be in place: %v", p, err)
	}
}

func TestPlanRefusesTraversalBundleID(t *testing.T) {
	home := newHome(t)
	for _, id := range []string{"../../Documents", "io.cadu/../../../Documents", "..", "."} {
		t.Run(id, func(t *testing.T) {
			appDir := fakeApp(t, home, "Evil", id, "Evil")
			defer os.RemoveAll(appDir)
			doc := filepath.Join(home, "Documents", "thesis.docx")
			seedFile(t, doc, 10)

			plan, err := PlanUninstall(id, true)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatalf("bundle ID %q should be refused; leftovers=%+v", id, plan.Leftovers)
			}
			if _, err := Execute(plan, false, nil); err == nil {
				t.Fatal("Execute of a refused plan should fail")
			}
			assertExists(t, doc)
			assertExists(t, appDir)
		})
	}
}

func TestPlanRefusesUnsafeAppName(t *testing.T) {
	home := newHome(t)
	// "...app" → name ".." (resolves to ~/Library); ".app" → empty name
	// (resolves to the whole Application Support/Caches/Logs).
	for _, name := range []string{"..", ""} {
		t.Run("name="+name, func(t *testing.T) {
			const id = "io.cadu.weird"
			appDir := fakeApp(t, home, name, id, "Weird")
			defer os.RemoveAll(appDir)
			keep := filepath.Join(home, "Library", "Application Support", "Other", "data")
			seedFile(t, keep, 10)

			plan, err := PlanUninstall(id, true)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatalf("app name %q should be refused; leftovers=%+v", name, plan.Leftovers)
			}
			Execute(plan, false, nil)
			assertExists(t, keep)
			assertExists(t, appDir)
		})
	}
}

// Plan is public (library): the action boundary revalidates the plan's shape
// instead of trusting whoever built it — and refuses BEFORE moving anything.
func TestExecuteRefusesHandCraftedLeftover(t *testing.T) {
	home := newHome(t)
	appDir := fakeApp(t, home, "Good", "io.cadu.good", "Good")
	doc := filepath.Join(home, "Documents", "thesis.docx")
	seedFile(t, doc, 10)
	plan, err := PlanUninstall("io.cadu.good", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		filepath.Join(home, "Documents"),
		filepath.Join(home, "Library", "Caches"),
		filepath.Join(home, "Library", "Caches", "..", "..", "Documents"),
		filepath.Join(home, "Library", "Caches", "io.cadu.good", "sub"),
	} {
		plan.Leftovers = []Leftover{{Path: bad, Kind: LeftoverCache, Evidence: "bundle-id"}}
		if _, err := Execute(plan, false, nil); err == nil {
			t.Fatalf("forged leftover %q should be refused", bad)
		}
		assertExists(t, doc)
		assertExists(t, appDir)
	}
}

func TestExecuteRefusesHandCraftedAppPath(t *testing.T) {
	home := newHome(t)
	docs := filepath.Join(home, "Documents")
	seedFile(t, filepath.Join(docs, "thesis.docx"), 10)
	for _, p := range []string{docs, filepath.Join(home, "Applications", "..", "Documents")} {
		plan := &Plan{App: App{Name: "X", BundleID: "io.cadu.x", Path: p}}
		if _, err := Execute(plan, false, nil); err == nil {
			t.Fatalf("forged app path %q should be refused", p)
		}
		assertExists(t, docs)
	}
}

// plutil sorts keys: the CFBundleIdentifier of a NESTED dict
// (NSExtension) came later and overrode the top-level one — `--with-data`
// targeted ANOTHER app's data. Only the root dict counts.
func TestReadInfoPlistOnlyTopLevelKeys(t *testing.T) {
	home := newHome(t)
	app := filepath.Join(home, "Applications", "Sly.app", "Contents")
	os.MkdirAll(app, 0o755)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleExecutable</key><string>Sly</string>
	<key>CFBundleIdentifier</key><string>io.cadu.sly</string>
	<key>CFBundleURLTypes</key><array><string>com.google.Chrome</string></array>
	<key>NSExtension</key><dict>
		<key>CFBundleExecutable</key><string>Google Chrome</string>
		<key>CFBundleIdentifier</key><string>com.google.Chrome</string>
	</dict>
</dict></plist>`
	os.WriteFile(filepath.Join(app, "Info.plist"), []byte(plist), 0o644)
	id, exe, err := readInfoPlist(filepath.Dir(app))
	if err != nil {
		t.Fatal(err)
	}
	if id != "io.cadu.sly" || exe != "Sly" {
		t.Fatalf("readInfoPlist = (%q, %q), want (io.cadu.sly, Sly)", id, exe)
	}
}
