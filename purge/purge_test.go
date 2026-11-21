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

// setup cria um HOME temporário com raiz de projetos configurada.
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
	// artifact de projeto de verdade: com o arquivo de projeto ao lado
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

// Artifact idle há muito tempo é elegível; recente não.
func TestDiscoverAgeRule(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour) // velho
	makeArtifact(t, proj, "dist", 1024, time.Hour)               // recente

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
		t.Error("node_modules idle 30d deveria ser elegível")
	}
	if byName["dist"].Eligible || byName["dist"].Reason != "active (younger than threshold)" {
		t.Errorf("dist recente não deveria ser elegível: %+v", byName["dist"])
	}
}

// Proteções: .git aninhado e chave de deploy tornam o artifact intocável.
func TestDiscoverProtections(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	nm := makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour)
	os.MkdirAll(filepath.Join(nm, ".git"), 0o755) // repo aninhado!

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
			t.Fatalf("artifact protegido marcado elegível: %+v", a)
		}
		if a.Reason == "" {
			t.Fatalf("proteção sem motivo: %+v", a)
		}
	}
}

// Execute só deleta elegíveis; protegidos ficam intactos. Oplog registra.
func TestExecuteOnlyEligible(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	os.MkdirAll(proj, 0o755)
	nm := makeArtifact(t, proj, "node_modules", 4096, 30*24*time.Hour)
	tgt := makeArtifact(t, proj, "target", 2048, time.Hour) // ativo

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
		t.Error("node_modules elegível deveria ter sido removido")
	}
	if _, err := os.Stat(tgt); err != nil {
		t.Error("target ativo deveria ficar intacto")
	}
	recs, _ := log.Read()
	if len(recs) != 1 || recs[0].Reason != "purge:artifact" {
		t.Fatalf("oplog deveria registrar 1 purge, got %+v", recs)
	}
}

// Raízes custom substituem defaults; arquivo inexistente usa defaults.
func TestRootsConfig(t *testing.T) {
	home := setup(t, "~/work/clients\n# comentário\n")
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
		t.Fatalf("sem config deveria usar defaults, got %v (%v)", rs, err)
	}
}

// Raiz ampla demais faria o walk (profundidade 6) achar build/dist/vendor
// dentro de ~/Library ou ~/Documents e apagar PERMANENTEMENTE: recusa
// fail-closed, como whitelist malformada (ADR-016).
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

// Artifact é público (lib): Execute só apaga dentro das raízes ativas e
// pelo funil, e registra a recusa no oplog em vez de engolir.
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
		t.Fatalf("total = %d, nada forjado deveria ser apagado", total)
	}
	for _, p := range []string{outside, notArtifact, docs} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s deveria continuar no lugar: %v", p, err)
		}
	}
	recs, _ := log.Read()
	if len(recs) != len(arts) {
		t.Fatalf("oplog deveria registrar %d recusas, got %+v", len(arts), recs)
	}
	for _, r := range recs {
		if r.Mode != core.ModeSkipped {
			t.Errorf("registro deveria ser skipped: %+v", r)
		}
	}
}

// ExecuteRoots: embutidor que descobriu com DiscoverRoots executa contra
// as MESMAS raízes (não as do arquivo de config).
func TestExecuteRootsUsesInjectedRoots(t *testing.T) {
	home := setup(t, "~/www")
	nm := makeArtifact(t, filepath.Join(home, "clients", "x"), "node_modules", 64, 30*24*time.Hour)
	arts, err := DiscoverRoots(context.Background(), []string{"~/clients"}, 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if total := Execute(arts, 7*24*time.Hour, nil); total != 0 {
		t.Fatalf("Execute (raízes do config) apagou fora delas: %d", total)
	}
	if total := ExecuteRoots(arts, []string{"~/clients"}, 7*24*time.Hour, nil); total != 64 {
		t.Fatalf("ExecuteRoots total = %d, want 64", total)
	}
	if _, err := os.Stat(nm); !os.IsNotExist(err) {
		t.Fatal("node_modules deveria ter sido removido")
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// .git só protegia repo ANINHADO. Artifact com arquivo VERSIONADO no repo
// do projeto pai (dist/ commitado em GitHub Action, vendor/ commitado em
// Go) não é lixo rebuildável: é conteúdo do repo — fica (ADR-017).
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
		t.Fatalf("dist versionado deveria ser protegido: %+v", a)
	}
	if a := byPath[nm]; !a.Eligible {
		t.Fatalf("node_modules ignorado deveria ser elegível: %+v", a)
	}
}

// Versionado DEPOIS do preview: a re-inspeção no limite da ação protege.
func TestExecuteRechecksGitTracked(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "lib")
	dist := makeArtifact(t, proj, "dist", 100, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("dist/\n"), 0o644) // saída de build ignorada

	arts, err := Discover(context.Background(), 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 1 || !arts[0].Eligible {
		t.Fatalf("dist não versionado deveria ser elegível: %+v", arts)
	}
	gitRun(t, proj, "add", "-f", "dist") // passou a ser versionado depois da prévia
	if total := Execute(arts, 7*24*time.Hour, nil); total != 0 {
		t.Fatalf("dist versionado após o preview foi apagado (%d bytes)", total)
	}
	if _, err := os.Stat(filepath.Join(dist, "payload.bin")); err != nil {
		t.Fatal("dist versionado deveria continuar no lugar")
	}
}

// Repo não confiável (zip/tarball com .git/ dentro de uma raiz de purge):
// `git ls-files` executava o core.fsmonitor do .git/config — execução de
// código só por rodar `tatu purge --dry-run` ou abrir o app (ADR-019).
func TestGitCheckNeverRunsRepoConfiguredCommands(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "baixado")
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
		t.Fatal("tatu executou o core.fsmonitor do repositório analisado")
	}
}

// GIT_DIR/GIT_WORK_TREE herdados (hook, IDE) apontavam o ls-files para
// OUTRO repo e o dist versionado parecia não versionado.
func TestGitCheckIgnoresInheritedGitEnv(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "lib")
	dist := makeArtifact(t, proj, "dist", 10, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	gitRun(t, proj, "add", "dist")
	other := filepath.Join(home, "outro")
	os.MkdirAll(other, 0o755)
	gitRun(t, other, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)

	if reason := gitTracked(dist); reason == "" {
		t.Fatal("dist versionado deveria continuar protegido com GIT_* herdado")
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

// build/dist/target/vendor/.build são nomes GENÉRICOS: um pacote Go
// `internal/build` (código-fonte, fora do git, parado) era elegível para
// exclusão permanente. Sem arquivo de projeto ao lado, fica (ADR-026).
func TestGenericArtifactNeedsProjectMarker(t *testing.T) {
	home := setup(t, "~/www")
	src := filepath.Join(home, "www", "tool", "internal", "build")
	oldFile(t, filepath.Join(src, "build.go"))
	a := inspectArtifact(src, time.Now().Add(-7*24*time.Hour))
	if a.Eligible || !strings.Contains(a.Reason, "project file") {
		t.Fatalf("pasta build sem arquivo de projeto deveria ficar: %+v", a)
	}
	os.WriteFile(filepath.Join(filepath.Dir(src), "package.json"), []byte("{}"), 0o644)
	if a := inspectArtifact(src, time.Now().Add(-7*24*time.Hour)); !a.Eligible {
		t.Fatalf("com package.json ao lado é artifact de build: %+v", a)
	}
}

// Num repo, arquivo NOVO (nem versionado nem ignorado) dentro do artifact é
// trabalho não commitado: ls-files só protegia o que já era versionado.
func TestUntrackedUnignoredFilesInRepoAreProtected(t *testing.T) {
	home := setup(t, "~/www")
	proj := filepath.Join(home, "www", "app")
	build := makeArtifact(t, proj, "build", 10, 30*24*time.Hour)
	gitRun(t, proj, "init", "-q")
	gitRun(t, proj, "add", "package.json")
	gitRun(t, proj, "commit", "-q", "-m", "init")
	cutoff := time.Now().Add(-7 * 24 * time.Hour)

	if a := inspectArtifact(build, cutoff); a.Eligible || !strings.Contains(a.Reason, "untracked") {
		t.Fatalf("build/ com arquivo novo não ignorado deveria ficar: %+v", a)
	}
	os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("build/\n"), 0o644)
	if a := inspectArtifact(build, cutoff); !a.Eligible {
		t.Fatalf("build/ ignorado pelo projeto é saída de build: %+v", a)
	}
}

func lockDir(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "segredo"), []byte("x"), 0o644)
	os.Chmod(dir, 0)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// Subpasta ilegível: o scan media só a parte legível (idade e tamanho
// errados), o artifact virava elegível e o RemoveAll parava no meio.
// Regra 8: scan parcial nunca alimenta deleção.
func TestPartialScanIsNeverEligible(t *testing.T) {
	home := setup(t, "~/www")
	nm := makeArtifact(t, filepath.Join(home, "www", "app"), "node_modules", 100, 30*24*time.Hour)
	lockDir(t, filepath.Join(nm, "pkg-trancado"))
	a := inspectArtifact(nm, time.Now().Add(-7*24*time.Hour))
	if a.Eligible || !strings.Contains(a.Reason, "unverifiable") {
		t.Fatalf("scan parcial não pode ser elegível: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(nm, "payload.bin")); err != nil {
		t.Fatal("nada deveria ter sido apagado")
	}
}

// Chave dentro do artifact = protegido. A checagem diferenciava caixa
// (ID_RSA, .PEM passavam) e ignorava formatos comuns de chave/certificado.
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
			os.Chtimes(dir, past, past) // velho: só a chave pode proteger
			a := inspectArtifact(dir, time.Now().Add(-7*24*time.Hour))
			if a.Eligible || !strings.Contains(a.Reason, "key") {
				t.Fatalf("%s dentro do artifact deveria proteger por chave: %+v", name, a)
			}
		})
	}
}
