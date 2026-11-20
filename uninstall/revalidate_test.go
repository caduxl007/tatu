package uninstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// O app pode ter sido aberto entre o plano e a confirmação (o picker
// interativo e o prompt SIM levam segundos ou minutos). Execute re-checa
// o estado de execução no limite da ação — o plano é foto antiga.
func TestExecuteRefusesAppStartedAfterPlan(t *testing.T) {
	home := newHome(t)
	// "Finder" está sempre rodando no macOS: simula o app aberto depois.
	appDir := fakeApp(t, home, "Finder", "io.cadu.fake-finder", "Finder")
	plan, err := PlanUninstall("io.cadu.fake-finder", false)
	if err != nil {
		t.Fatal(err)
	}
	// plano stale: no momento do plano o app NÃO rodava
	plan.Refusal = ""
	plan.App.Running = false

	if _, err := Execute(plan, false, nil); err == nil {
		t.Fatal("Execute deveria recusar app em execução no momento da ação")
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

// Orphan é público (lib): ExecuteOrphans revalida com o MESMO predicado do
// FindOrphans, e só move filho direto de uma raiz de órfãos.
func TestExecuteOrphansRefusesHandCrafted(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	docs := filepath.Join(home, "Documents")
	seedFile(t, filepath.Join(docs, "tese.docx"), 10)
	apple := filepath.Join(home, "Library", "Caches", "com.apple.never")
	seedFile(t, filepath.Join(apple, "x"), 10)
	nested := filepath.Join(home, "Library", "Caches", "io.fantasma.app", "sub.dir.x")
	seedFile(t, filepath.Join(nested, "x"), 10)
	helper := filepath.Join(home, "Library", "Caches", "io.fantasma.app.ShipIt")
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
			t.Fatalf("órfão forjado %q deveria ser recusado: total=%d errs=%v", p, total, errs)
		}
	}
	assertExists(t, docs)
	assertExists(t, apple)
	assertExists(t, nested)
	assertExists(t, helper)
}

// Órfão que voltou a ter dono (app reinstalado entre o preview e a ação)
// fica — inclusive no dry-run, que tem que prever exatamente a ação.
func TestExecuteOrphansSkipsReinstalledApp(t *testing.T) {
	home := newHome(t)
	withFakeSystemApps(t, home)
	ghost := filepath.Join(home, "Library", "Caches", "io.fantasma.app")
	seedFile(t, filepath.Join(ghost, "x"), 100)
	orphans := FindOrphans()
	if len(orphans) != 1 {
		t.Fatalf("orphans = %+v, want 1", orphans)
	}

	fakeApp(t, home, "Fantasma", "io.fantasma.app", "Fantasma") // reinstalado

	for _, dry := range []bool{true, false} {
		total, errs := ExecuteOrphans(orphans, dry, nil)
		if total != 0 || len(errs) != 1 {
			t.Fatalf("dry=%v: órfão reinstalado deveria ficar: total=%d errs=%v", dry, total, errs)
		}
	}
	assertExists(t, ghost)
}

// Leftovers derivam de BundleID/Name do plano: um plano com o bundle de
// um app e o ID de OUTRO levaria os dados do outro.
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
		t.Fatal("plano com bundle ID trocado deveria ser recusado")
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

// Detecção de app aberto falhava ABERTA: helper/login item rodando de
// dentro do bundle não contava, plist sem CFBundleExecutable pulava a
// checagem, e `ps` falhando = "nada rodando".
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
		{"helper dentro do bundle", "io.cadu.tool", []string{"/sbin/launchd", helper}, nil},
		{"sem CFBundleExecutable, processo do bundle", "io.cadu.bare", []string{filepath.Join(noExec, "Contents", "MacOS", "Bare")}, nil},
		{"ps falhou", "io.cadu.tool", nil, errors.New("ps indisponível")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withProcesses(t, c.procs, c.err)
			plan, err := PlanUninstall(c.id, false)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatal("deveria recusar: app em execução ou não verificável")
			}
			plan.Refusal = "" // plano velho/forjado: o limite da ação também checa
			if _, err := Execute(plan, false, nil); err == nil {
				t.Fatal("Execute deveria recusar")
			}
			assertExists(t, plan.App.Path)
		})
	}
	withProcesses(t, []string{"/sbin/launchd"}, nil)
	if plan, _ := PlanUninstall("io.cadu.tool", false); plan.Refusal != "" {
		t.Fatalf("nada do bundle rodando: não deveria recusar (%s)", plan.Refusal)
	}
}

// ADR-013 promete o sibling guard em TODO --with-data; o caminho de um app
// só (--bundle) não tinha.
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
		t.Fatal("outra cópia instalada: dados pessoais têm que ficar")
	}
}
