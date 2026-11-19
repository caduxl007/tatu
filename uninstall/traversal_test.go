package uninstall

import (
	"os"
	"path/filepath"
	"testing"
)

// Bundle ID e nome do app vêm de dados do próprio app (Info.plist e nome
// do arquivo .app). Viraram caminho sem validação: um CFBundleIdentifier
// "../../Documents" fazia `uninstall --with-data` mandar ~/Documents
// inteiro para a Lixeira (ADR-015).

func assertExists(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("%s deveria continuar no lugar: %v", p, err)
	}
}

func TestPlanRefusesTraversalBundleID(t *testing.T) {
	home := newHome(t)
	for _, id := range []string{"../../Documents", "io.cadu/../../../Documents", "..", "."} {
		t.Run(id, func(t *testing.T) {
			appDir := fakeApp(t, home, "Evil", id, "Evil")
			defer os.RemoveAll(appDir)
			doc := filepath.Join(home, "Documents", "tese.docx")
			seedFile(t, doc, 10)

			plan, err := PlanUninstall(id, true)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatalf("bundle ID %q deveria ser recusado; leftovers=%+v", id, plan.Leftovers)
			}
			if _, err := Execute(plan, false, nil); err == nil {
				t.Fatal("Execute de plano recusado deveria falhar")
			}
			assertExists(t, doc)
			assertExists(t, appDir)
		})
	}
}

func TestPlanRefusesUnsafeAppName(t *testing.T) {
	home := newHome(t)
	// "...app" → nome ".." (resolve para ~/Library); ".app" → nome vazio
	// (resolve para Application Support/Caches/Logs inteiros).
	for _, name := range []string{"..", ""} {
		t.Run("name="+name, func(t *testing.T) {
			const id = "io.cadu.weird"
			appDir := fakeApp(t, home, name, id, "Weird")
			defer os.RemoveAll(appDir)
			keep := filepath.Join(home, "Library", "Application Support", "Outro", "dados")
			seedFile(t, keep, 10)

			plan, err := PlanUninstall(id, true)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Refusal == "" {
				t.Fatalf("nome de app %q deveria ser recusado; leftovers=%+v", name, plan.Leftovers)
			}
			Execute(plan, false, nil)
			assertExists(t, keep)
			assertExists(t, appDir)
		})
	}
}

// Plan é público (lib): o limite da ação revalida o formato do plano em
// vez de confiar em quem o montou — e recusa ANTES de mover qualquer coisa.
func TestExecuteRefusesHandCraftedLeftover(t *testing.T) {
	home := newHome(t)
	appDir := fakeApp(t, home, "Good", "io.cadu.good", "Good")
	doc := filepath.Join(home, "Documents", "tese.docx")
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
			t.Fatalf("leftover forjado %q deveria ser recusado", bad)
		}
		assertExists(t, doc)
		assertExists(t, appDir)
	}
}

func TestExecuteRefusesHandCraftedAppPath(t *testing.T) {
	home := newHome(t)
	docs := filepath.Join(home, "Documents")
	seedFile(t, filepath.Join(docs, "tese.docx"), 10)
	for _, p := range []string{docs, filepath.Join(home, "Applications", "..", "Documents")} {
		plan := &Plan{App: App{Name: "X", BundleID: "io.cadu.x", Path: p}}
		if _, err := Execute(plan, false, nil); err == nil {
			t.Fatalf("app path forjado %q deveria ser recusado", p)
		}
		assertExists(t, docs)
	}
}
