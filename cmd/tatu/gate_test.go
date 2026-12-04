package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caduxl007/tatu/uninstall"
)

// Confirmation gate (rule 1 / ADR-003): real mode requires --yes or a
// typed "SIM" on a TTY. The tests run each destructive command end to end
// in a temporary HOME and prove that NOTHING is touched without the gate —
// and that with --yes the action happens (the gate is not decorative).

func hermeticCLI(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	origApps, origSys, origSpot := uninstall.AppsRoots, uninstall.SystemAppsRoots, uninstall.SpotlightBundleIDs
	uninstall.AppsRoots = []string{"~/Applications"}
	uninstall.SystemAppsRoots = []string{filepath.Join(home, "SystemApps")}
	uninstall.SpotlightBundleIDs = func() []string { return nil } // nothing from the real machine
	t.Cleanup(func() {
		uninstall.AppsRoots, uninstall.SystemAppsRoots, uninstall.SpotlightBundleIDs = origApps, origSys, origSpot
	})

	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	origOut := os.Stdout
	os.Stdout = devnull // JSON and prompt do not pollute the test output
	t.Cleanup(func() { os.Stdout = origOut; devnull.Close() })
	return home
}

// stdinPipe: non-TTY stdin (script, CI, app).
func stdinPipe(t *testing.T) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	swapStdin(t, r)
}

// stdinTTYEmpty: /dev/null is a character device — it passes as a TTY and
// the answer read is empty (user pressed enter without typing SIM).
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
	// setup creates the target and returns the path that only disappears with --yes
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
				p := filepath.Join(home, "Library", "Caches", "io.ghost.app")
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
		t.Fatalf("%s should still be in place: %v", p, err)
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
				t.Fatalf("without --yes and without a TTY it should refuse, citing --yes, err=%v", err)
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
			if err == nil || !strings.Contains(err.Error(), "aborted") {
				t.Fatalf("TTY without SIM should abort, err=%v", err)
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
				t.Fatalf("dry-run should not fail: %v", err)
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
				t.Fatalf("--yes should execute: %v", err)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("with --yes %s should have been removed (err=%v)", target, err)
			}
		})
	}
}

// The flag package stops at the first non-flag argument: in
// `tatu purge --yes ~/code --dry-run` the --dry-run was IGNORED and purge
// ran for real. A stray argument is now refused before anything else.
func TestStrayArgumentIsRefusedBeforeActing(t *testing.T) {
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			target := c.setup(t, home)
			stdinPipe(t)
			err := c.run("--yes", "stray", "--dry-run")
			if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
				t.Fatalf("stray argument should be refused, err=%v", err)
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
		if err := run(); err == nil || !strings.Contains(err.Error(), "unexpected argument") {
			t.Errorf("%s: stray argument should be refused, err=%v", name, err)
		}
	}
}

// Rule 1 (preview before anything): the prompt said "will DELETE the items
// above" with nothing above — the list only appeared AFTER the SIM.
func TestPromptComesAfterTheList(t *testing.T) {
	marks := map[string]string{
		"clean":               "User app cache",
		"uninstall":           "FakeTool",
		"uninstall-leftovers": "io.ghost.app",
		"purge":               "node_modules",
	}
	for _, c := range gateCases() {
		t.Run(c.name, func(t *testing.T) {
			home := hermeticCLI(t)
			c.setup(t, home)
			if c.name == "uninstall" { // what goes along with --with-data too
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
			prompt := strings.Index(text, "Confirm?")
			if prompt < 0 {
				t.Fatalf("no prompt: %q", text)
			}
			if !strings.Contains(text[:prompt], marks[c.name]) {
				t.Errorf("the affected item (%s) does not appear BEFORE the prompt:\n%s", marks[c.name], text[:prompt])
			}
			if c.name == "uninstall" && !strings.Contains(text[:prompt], "Caches/io.cadu.faketool") {
				t.Errorf("--with-data leftovers do not appear before the prompt:\n%s", text[:prompt])
			}
		})
	}
}

// Rule 9: if operations.log cannot be written, the command reports it
// (error and exit code) instead of carrying on as if everything had been
// recorded.
func TestOplogFailureIsReported(t *testing.T) {
	home := hermeticCLI(t)
	seed(t, filepath.Join(home, "Library", "Caches", "FakeApp", "payload.bin"), time.Time{})
	os.MkdirAll(filepath.Join(home, "Library", "Logs", "tatu", "operations.log"), 0o755) // not a file
	stdinPipe(t)
	err := cmdClean([]string{"--yes", "--json"})
	if err == nil || !strings.Contains(err.Error(), "operations.log") {
		t.Fatalf("oplog failure should be reported, err=%v", err)
	}
}

// A .app file name is third-party data: with ESC/CR inside, the listing
// and the confirmation prompt used to be repainted by the name itself.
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
			t.Errorf("output contains %q coming from the app name:\n%q", bad, data)
		}
	}
}
