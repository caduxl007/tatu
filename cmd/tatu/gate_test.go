package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caduxl007/tatu/uninstall"
)

// Portão de confirmação (regra 1 / ADR-003): modo real exige --yes ou
// "SIM" digitado num TTY. Os testes rodam cada comando destrutivo de
// ponta a ponta num HOME temporário e provam que NADA é tocado sem o
// portão — e que com --yes a ação acontece (o portão não é decorativo).

func hermeticCLI(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	origApps, origSys, origSpot := uninstall.AppsRoots, uninstall.SystemAppsRoots, uninstall.SpotlightBundleIDs
	uninstall.AppsRoots = []string{"~/Applications"}
	uninstall.SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	uninstall.SpotlightBundleIDs = func() []string { return nil } // nada da máquina real
	t.Cleanup(func() {
		uninstall.AppsRoots, uninstall.SystemAppsRoots, uninstall.SpotlightBundleIDs = origApps, origSys, origSpot
	})

	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	origOut := os.Stdout
	os.Stdout = devnull // JSON e prompt não poluem a saída do teste
	t.Cleanup(func() { os.Stdout = origOut; devnull.Close() })
	return home
}

// stdinPipe: stdin não-TTY (script, CI, app).
func stdinPipe(t *testing.T) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	swapStdin(t, r)
}

// stdinTTYEmpty: /dev/null é dispositivo de caractere — passa por TTY e
// a resposta lida é vazia (usuário apertou enter sem digitar SIM).
func stdinTTYEmpty(t *testing.T) {
	t.Helper()
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	swapStdin(t, f)
}

func swapStdin(t *testing.T, f *os.File) {
	orig := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = orig; f.Close() })
}

func seed(t *testing.T, path string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	if !mtime.IsZero() {
		os.Chtimes(path, mtime, mtime)
		os.Chtimes(filepath.Dir(path), mtime, mtime)
	}
}

func fakeBundle(t *testing.T, home string) string {
	t.Helper()
	app := filepath.Join(home, "Applications", "FakeTool.app")
	seed(t, filepath.Join(app, "Contents", "MacOS", "FakeTool"), time.Time{})
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>io.cadu.faketool</string>
	<key>CFBundleExecutable</key><string>FakeTool</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

type gateCase struct {
	name string
	// setup cria o alvo e devolve o caminho que só some com --yes
	setup func(t *testing.T, home string) string
	run   func(extra ...string) error
}

func gateCases() []gateCase {
	old := time.Now().Add(-60 * 24 * time.Hour)
	return []gateCase{
		{
			name: "clean",
			setup: func(t *testing.T, home string) string {
				p := filepath.Join(home, "Library", "Caches", "FakeApp", "payload.bin")
				seed(t, p, time.Time{})
				return p
			},
			run: func(extra ...string) error { return cmdClean(append([]string{"--json"}, extra...)) },
		},
		{
			name: "uninstall",
			setup: func(t *testing.T, home string) string {
				return fakeBundle(t, home)
			},
			run: func(extra ...string) error {
				return cmdUninstall(append([]string{"--bundle", "io.cadu.faketool", "--json"}, extra...))
			},
		},
		{
			name: "uninstall-leftovers",
			setup: func(t *testing.T, home string) string {
				p := filepath.Join(home, "Library", "Caches", "io.fantasma.app")
				seed(t, filepath.Join(p, "x"), time.Time{})
				return p
			},
			run: func(extra ...string) error {
				return cmdUninstall(append([]string{"--leftovers", "--json"}, extra...))
			},
		},
		{
			name: "purge",
			setup: func(t *testing.T, home string) string {
				seed(t, filepath.Join(home, ".config", "tatu", "purge_roots"), time.Time{})
				os.WriteFile(filepath.Join(home, ".config", "tatu", "purge_roots"), []byte("~/www\n"), 0o644)
				p := filepath.Join(home, "www", "app", "node_modules")
				seed(t, filepath.Join(p, "pkg.js"), old)
				os.Chtimes(p, old, old)
				return p
			},
			run: func(extra ...string) error { return cmdPurge(append([]string{"--json"}, extra...)) },
		},
	}
}

func mustStay(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("%s deveria continuar no lugar: %v", p, err)
	}
}

func TestGateRefusesWithoutYesOnNonTTY(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinPipe(t)
			err := c.run()
			if err == nil || !strings.Contains(err.Error(), "--yes") {
				t.Fatalf("sem --yes e sem TTY deveria recusar citando --yes, err=%v", err)
			}
			mustStay(t, target)
		})
	}
}

func TestGateAbortsWithoutSIMOnTTY(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinTTYEmpty(t)
			err := c.run()
			if err == nil || !strings.Contains(err.Error(), "abortado") {
				t.Fatalf("TTY sem SIM deveria abortar, err=%v", err)
			}
			mustStay(t, target)
		})
	}
}

func TestGateDryRunTouchesNothing(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinPipe(t)
			if err := c.run("--dry-run"); err != nil {
				t.Fatalf("dry-run não deveria falhar: %v", err)
			}
			mustStay(t, target)
		})
	}
}

func TestGateYesActs(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinPipe(t)
			if err := c.run("--yes"); err != nil {
				t.Fatalf("--yes deveria executar: %v", err)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("com --yes %s deveria ter saído do lugar (err=%v)", target, err)
			}
		})
	}
}

// O pacote flag para no primeiro argumento que não é flag: em
// `tatu purge --yes ~/code --dry-run` o --dry-run era IGNORADO e o purge
// rodava de verdade. Argumento solto agora é recusado antes de tudo.
func TestStrayArgumentIsRefusedBeforeActing(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinPipe(t)
			err := c.run("--yes", "solto", "--dry-run")
			if err == nil || !strings.Contains(err.Error(), "argumento inesperado") {
				t.Fatalf("argumento solto deveria ser recusado, err=%v", err)
			}
			mustStay(t, target)
		})
	}
}

func TestStrayArgumentRefusedOnReadOnlyCommands(t *testing.T) {
	hermeticCLI(t)
	for name, run := range map[string]func() error{
		"history":   func() error { return cmdHistory([]string{"--json", "x"}) },
		"whitelist": func() error { return cmdWhitelist([]string{"add", "/tmp/x"}) },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "argumento inesperado") {
			t.Errorf("%s: argumento solto deveria ser recusado, err=%v", name, err)
		}
	}
}

// Regra 1 (preview antes de tudo): o prompt dizia "vai DELETAR os itens
// acima" sem nada acima — a lista só aparecia DEPOIS do SIM.
func TestPromptComesAfterTheList(t *testing.T) {
	marks := map[string]string{
		"clean":               "User app cache",
		"uninstall":           "FakeTool",
		"uninstall-leftovers": "io.fantasma.app",
		"purge":               "node_modules",
	}
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			c.setup(t, home)
			if c.name == "uninstall" { // o que vai junto com --with-data também
				seed(t, filepath.Join(home, "Library", "Caches", "io.cadu.faketool", "x"), time.Time{})
			}
			out := filepath.Join(t.TempDir(), "stdout")
			f, _ := os.Create(out)
			orig := os.Stdout
			os.Stdout = f
			stdinTTYEmpty(t)
			extra := []string{}
			if c.name == "uninstall" {
				extra = []string{"--with-data"}
			}
			c.run(extra...)
			os.Stdout = orig
			f.Close()
			data, _ := os.ReadFile(out)
			text := string(data)
			prompt := strings.Index(text, "Confirmar?")
			if prompt < 0 {
				t.Fatalf("sem prompt: %q", text)
			}
			if !strings.Contains(text[:prompt], marks[c.name]) {
				t.Errorf("o item afetado (%s) não aparece ANTES do prompt:\n%s", marks[c.name], text[:prompt])
			}
			if c.name == "uninstall" && !strings.Contains(text[:prompt], "Caches/io.cadu.faketool") {
				t.Errorf("leftovers do --with-data não aparecem antes do prompt:\n%s", text[:prompt])
			}
		})
	}
}

// Regra 9: se o operations.log não puder ser escrito, o comando avisa
// (erro e código de saída), em vez de seguir como se tudo tivesse sido
// registrado.
func TestOplogFailureIsReported(t *testing.T) {
	home := hermeticCLI(t)
	seed(t, filepath.Join(home, "Library", "Caches", "FakeApp", "payload.bin"), time.Time{})
	os.MkdirAll(filepath.Join(home, "Library", "Logs", "tatu", "operations.log"), 0o755) // não é arquivo
	stdinPipe(t)
	err := cmdClean([]string{"--yes", "--json"})
	if err == nil || !strings.Contains(err.Error(), "operations.log") {
		t.Fatalf("falha do oplog deveria ser reportada, err=%v", err)
	}
}

// Nome de arquivo .app é dado de terceiros: com ESC/CR dentro, a listagem
// e o prompt de confirmação eram repintados pelo próprio nome.
func TestUntrustedNamesCannotInjectTerminalEscapes(t *testing.T) {
	home := hermeticCLI(t)
	evil := "Evil\x1b[2J\rApp"
	app := filepath.Join(home, "Applications", evil+".app", "Contents")
	os.MkdirAll(app, 0o755)
	os.WriteFile(filepath.Join(app, "Info.plist"), []byte(`<?xml version="1.0"?><plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>io.cadu.evil</string></dict></plist>`), 0o644)
	seed(t, filepath.Join(home, "Library", "Caches", "io.cadu.evil", "x"), time.Time{})

	out := filepath.Join(t.TempDir(), "out")
	f, _ := os.Create(out)
	orig := os.Stdout
	os.Stdout = f
	cmdUninstall([]string{"--list"})
	stdinTTYEmpty(t)
	cmdUninstall([]string{"--bundle", "io.cadu.evil", "--with-data"})
	os.Stdout = orig
	f.Close()
	data, _ := os.ReadFile(out)
	for _, bad := range []string{"\x1b[2J", "\r"} {
		if strings.Contains(string(data), bad) {
			t.Errorf("saída contém %q vindo do nome do app:\n%q", bad, data)
		}
	}
}
