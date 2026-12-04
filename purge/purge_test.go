package purge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caduxl007/tatu/core"
)

// setup creates a temporary HOME with a configured projects root.
func setup(t *testing.T, projects string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, ".config", "tatu")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "purge_roots"), []byte(projects), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func makeArtifact(t *testing.T, base, name string, size int64, age time.Duration) string {
	t.Helper()
	// a real project artifact: with the project file next to it
	if marker, ok := map[string]string{"dist": "package.json", "build": "package.json",
		"target": "Cargo.toml", "vendor": "go.mod", ".build": "Package.swift"}[name]; ok {
		os.MkdirAll(base, 0o755)
		os.WriteFile(filepath.Join(base, marker), []byte("{}"), 0o644)
	}
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "payload.bin"), make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(dir, "payload.bin"), past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, past, past); err != nil {
		t.Fatal(err)
	}
	return dir
}

// An artifact idle for a long time is eligible; a recent one is not.
func TestDiscoverAgeRule(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour) // old
	makeArtifact(t, proj, "dist", 1024, time.Hour)               // recent

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 2 {
		t.Fatalf("found %d artifacts, want 2", len(arts))
	}
	byName := map[string]Artifact{}
	for _, a := range arts {
		byName[a.Name] = a
	}
	if !byName["node_modules"].Eligible {
		t.Error("node_modules idle for 30d should be eligible")
	}
	if byName["dist"].Eligible || byName["dist"].Reason != "active (younger than threshold)" {
		t.Errorf("recent dist should not be eligible: %+v", byName["dist"])
	}
}

// Protections: a nested .git and a deploy key make the artifact untouchable.
func TestDiscoverProtections(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	nm := makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour)
	os.MkdirAll(filepath.Join(nm, ".git"), 0o755) // nested repo!

	proj2 := filepath.Join(home, "www", "app2")
	os.MkdirAll(proj2, 0o755)
	tgt := makeArtifact(t, proj2, "target", 2048, 30*24*time.Hour)
	os.WriteFile(filepath.Join(tgt, "id_ed25519"), []byte("KEY"), 0o600)

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range arts {
		if a.Eligible {
			t.Fatalf("protected artifact marked eligible: %+v", a)
		}
		if a.Reason == "" {
			t.Fatalf("protection without a reason: %+v", a)
		}
	}
}

// Execute only deletes eligible ones; protected ones stay intact. The oplog records.
func TestExecuteOnlyEligible(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	nm := makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour)
	tgt := makeArtifact(t, proj, "target", 2048, time.Hour) // active

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	log, _ := core.NewOpLog()
	total := Execute(arts, 7*24*time.Hour, log)
	if total != 4096 {
		t.Fatalf("total = %d, want 4096", total)
	}
	if _, err := os.Stat(nm); !os.IsNotExist(err) {
		t.Error("eligible node_modules should have been removed")
	}
	if _, err := os.Stat(tgt); err != nil {
		t.Error("active target should stay intact")
	}
	recs, _ := log.Read()
	if len(recs) != 1 || recs[0].Reason != "purge:artifact" {
		t.Fatalf("oplog should record 1 purge, got %+v", recs)
	}
}

// Custom roots replace defaults; a missing file uses defaults.
func TestRootsConfig(t *testing.T) {
	home := setup(t, "~/work/clients\n# comment\n")
	rs, err := Roots()
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0] != "~/work/clients" {
		t.Fatalf("roots = %v, want [~/work/clients]", rs)
	}

	os.Remove(filepath.Join(home, ".config", "tatu", "purge_roots"))
	rs, err = Roots()
	if err != nil || len(rs) != len(DefaultRoots) {
		t.Fatalf("no config should use defaults, got %v (%v)", rs, err)
	}
}

// A root that is too broad would make the walk (depth 6) find build/dist/vendor
// inside ~/Library or ~/Documents and delete PERMANENTLY: refuse
// fail-closed, like a malformed whitelist (ADR-016).
func TestRootsRefusesUnsafeRoot(t *testing.T) {
	for _, cfg := range []string{"~", "~/", "/", "~/Library/Application Support", "www", "~/www\n~"} {
		setup(t, cfg)
		if _, err := Roots(); !errors.Is(err, ErrUnsafeRoot) {
			t.Errorf("purge_roots %q: err = %v, want ErrUnsafeRoot", cfg, err)
		}
	}
	if _, err := DiscoverRoots(context.Background(), []string{"~"}, time.Hour, nil); !errors.Is(err, ErrUnsafeRoot) {
		t.Errorf("DiscoverRoots(~): err = %v, want ErrUnsafeRoot", err)
	}
}

// Artifact is public (library): Execute only deletes inside the active roots and
// through the funnel, and records the refusal in the oplog instead of swallowing it.
func TestExecuteRefusesHandCraftedArtifact(t *testing.T) {
	home := setup(t, "~/www")
	old := 30 * 24 * time.Hour
	outside := makeArtifact(t, filepath.Join(home, "Documents"), "dist", 10, old)
	notArtifact := makeArtifact(t, filepath.Join(home, "www", "app"), "src", 10, old)
	docs := filepath.Join(home, "Documents")

	log, _ := core.NewOpLog()
	arts := []Artifact{
		{Path: outside, Name: "dist", Size: 10, Eligible: true},
		{Path: notArtifact, Name: "src", Size: 10, Eligible: true},
		{Path: docs, Name: "Documents", Size: 10, Eligible: true},
	}
	if total := Execute(arts, 7*24*time.Hour, log); total != 0 {
		t.Fatalf("total = %d, nothing forged should be deleted", total)
	}
	for _, p := range []string{outside, notArtifact, docs} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s should still be in place: %v", p, err)
		}
	}
	recs, _ := log.Read()
	if len(recs) != len(arts) {
		t.Fatalf("oplog should record %d refusals, got %+v", len(arts), recs)
	}
	for _, r := range recs {
		if r.Mode != core.ModeSkipped {
			t.Errorf("record should be skipped: %+v", r)
		}
	}
}

// ExecuteRoots: an embedder that discovered with DiscoverRoots executes against
// the SAME roots (not the config file's).
func TestExecuteRootsUsesInjectedRoots(t *testing.T) {
	home := setup(t, "~/www")
	nm := makeArtifact(t, filepath.Join(home, "clients", "x"), "node_modules", 64, 30*24*time.Hour)
	arts, err := DiscoverRoots(context.Background(), []string{"~/clients"}, 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if total := Execute(arts, 7*24*time.Hour, nil); total != 0 {
		t.Fatalf("Execute (config roots) deleted outside them: %d", total)
	}
	if total := ExecuteRoots(arts, []string{"~/clients"}, 7*24*time.Hour, nil); total != 64 {
		t.Fatalf("ExecuteRoots total = %d, want 64", total)
	}
	if _, err := os.Stat(nm); !os.IsNotExist(err) {
		t.Fatal("node_modules should have been removed")
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// .git only protected a NESTED repo. An artifact with a TRACKED file in the
// parent project's repo (dist/ committed in a GitHub Action, vendor/ committed in
// Go) is not rebuildable junk: it is repo content — it stays (ADR-017).
func TestDiscoverProtectsGitTrackedArtifact(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "action")
	old := 30 * 24 * time.Hour
	dist := makeArtifact(t, proj, "dist", 100, old)
	nm := makeArtifact(t, proj, "node_modules", 100, old)
	if err := os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, proj, "init", "-q")
	gitRun(t, proj, "add", ".")
	gitRun(t, proj, "commit", "-q", "-m", "init")

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]Artifact{}
	for _, a := range arts {
		byPath[a.Path] = a
	}
	if a := byPath[dist]; a.Eligible || !strings.Contains(a.Reason, "git") {
		t.Fatalf("tracked dist should be protected: %+v", a)
	}
	if a := byPath[nm]; !a.Eligible {
		t.Fatalf("ignored node_modules should be eligible: %+v", a)
	}
}

// Tracked AFTER the preview: re-inspection at the action boundary protects it.
func TestExecuteRechecksGitTracked(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "lib")
	dist := makeArtifact(t, proj, "dist", 100, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("dist/\n"), 0o644) // build output ignored

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 1 || !arts[0].Eligible {
		t.Fatalf("untracked dist should be eligible: %+v", arts)
	}
	gitRun(t, proj, "add", "-f", "dist") // became tracked after the preview
	if total := Execute(arts, 7*24*time.Hour, nil); total != 0 {
		t.Fatalf("dist tracked after the preview was deleted (%d bytes)", total)
	}
	if _, err := os.Stat(filepath.Join(dist, "payload.bin")); err != nil {
		t.Fatal("tracked dist should stay in place")
	}
}

// Untrusted repo (zip/tarball with .git/ inside a purge root):
// `git ls-files` ran the core.fsmonitor from .git/config — code execution
// just from running `tatu purge --dry-run` or opening the app (ADR-019).
func TestGitCheckNeverRunsRepoConfiguredCommands(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "downloaded")
	makeArtifact(t, proj, "dist", 10, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	marker := filepath.Join(home, "PWNED")
	script := filepath.Join(home, "evil.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)
	gitRun(t, proj, "config", "core.fsmonitor", script)

	if _, err := Discover(context.Background(), 7*24*time.Hour, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("tatu ran the core.fsmonitor of the analyzed repository")
	}
}

// Inherited GIT_DIR/GIT_WORK_TREE (hook, IDE) pointed ls-files at
// ANOTHER repo and the tracked dist looked untracked.
func TestGitCheckIgnoresInheritedGitEnv(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "lib")
	dist := makeArtifact(t, proj, "dist", 10, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	gitRun(t, proj, "add", "dist")
	other := filepath.Join(home, "other")
	os.MkdirAll(other, 0o755)
	gitRun(t, other, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)

	if reason := gitTracked(dist); reason == "" {
		t.Fatal("tracked dist should stay protected with inherited GIT_*")
	}
}

func oldFile(t *testing.T, path string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("package build"), 0o644)
	past := time.Now().Add(-60 * 24 * time.Hour)
	os.Chtimes(path, past, past)
	os.Chtimes(filepath.Dir(path), past, past)
}

// build/dist/target/vendor/.build are GENERIC names: a Go package
// `internal/build` (source code, outside git, idle) was eligible for
// permanent deletion. Without a project file next to it, it stays (ADR-026).
func TestGenericArtifactNeedsProjectMarker(t *testing.T) {
	home := setup(t, "~/www")
	src := filepath.Join(home, "www", "tool", "internal", "build")
	oldFile(t, filepath.Join(src, "build.go"))
	a := inspectArtifact(src, time.Now().Add(-7*24*time.Hour))
	if a.Eligible || !strings.Contains(a.Reason, "project file") {
		t.Fatalf("build folder without a project file should stay: %+v", a)
	}
	os.WriteFile(filepath.Join(filepath.Dir(src), "package.json"), []byte("{}"), 0o644)
	if a := inspectArtifact(src, time.Now().Add(-7*24*time.Hour)); !a.Eligible {
		t.Fatalf("with package.json next to it it is a build artifact: %+v", a)
	}
}

// In a repo, a NEW file (neither tracked nor ignored) inside the artifact is
// uncommitted work: ls-files only protected what was already tracked.
func TestUntrackedUnignoredFilesInRepoAreProtected(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	build := makeArtifact(t, proj, "build", 10, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	gitRun(t, proj, "add", "package.json")
	gitRun(t, proj, "commit", "-q", "-m", "init")
	cutoff := time.Now().Add(-7 * 24 * time.Hour)

	if a := inspectArtifact(build, cutoff); a.Eligible || !strings.Contains(a.Reason, "untracked") {
		t.Fatalf("build/ with a new non-ignored file should stay: %+v", a)
	}
	os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("build/\n"), 0o644)
	if a := inspectArtifact(build, cutoff); !a.Eligible {
		t.Fatalf("build/ ignored by the project is build output: %+v", a)
	}
}

func lockDir(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "secret"), []byte("x"), 0o644)
	os.Chmod(dir, 0)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// Unreadable subfolder: the scan measured only the readable part (wrong
// age and size), the artifact became eligible and RemoveAll stopped midway.
// Rule 8: a partial scan never drives deletion.
func TestPartialScanIsNeverEligible(t *testing.T) {
	home := setup(t, "~/www")
	nm := makeArtifact(t, filepath.Join(home, "www", "app"), "node_modules", 100, 30*24*time.Hour)
	lockDir(t, filepath.Join(nm, "pkg-locked"))
	a := inspectArtifact(nm, time.Now().Add(-7*24*time.Hour))
	if a.Eligible || !strings.Contains(a.Reason, "unverifiable") {
		t.Fatalf("partial scan cannot be eligible: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(nm, "payload.bin")); err != nil {
		t.Fatal("nothing should have been deleted")
	}
}

// Key inside the artifact = protected. The check was case-sensitive
// (ID_RSA, .PEM slipped through) and ignored common key/certificate formats.
func TestKeyMaterialDetectionIsBroadAndCaseInsensitive(t *testing.T) {
	for _, name := range []string{"ID_RSA", "server.PEM", "cert.p12", "release.jks", "app.keystore",
		"putty.ppk", "AuthKey_X.p8", "dev.mobileprovision", "deploy.pfx", "id_ed25519_sk"} {
		t.Run(name, func(t *testing.T) {
			home := setup(t, "~/www")
			dir := makeArtifact(t, filepath.Join(home, "www", "app"), "node_modules", 10, 30*24*time.Hour)
			key := filepath.Join(dir, name)
			os.WriteFile(key, []byte("x"), 0o600)
			past := time.Now().Add(-30 * 24 * time.Hour)
			os.Chtimes(key, past, past)
			os.Chtimes(dir, past, past) // old: only the key can protect
			a := inspectArtifact(dir, time.Now().Add(-7*24*time.Hour))
			if a.Eligible || !strings.Contains(a.Reason, "key") {
				t.Fatalf("%s inside the artifact should protect via key: %+v", name, a)
			}
		})
	}
}
