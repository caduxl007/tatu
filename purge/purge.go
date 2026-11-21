// Package purge encontra artefatos rebuildáveis de projetos (node_modules,
// target, dist…) com regra de idade. Proteções (ADR-011/017): artifact com
// .git aninhado, chave de deploy, arquivo versionado no repo pai ou idade
// não verificável NUNCA é candidato. Idade = atividade mais recente dentro do artifact (scan.Entry.ModTime).
package purge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
	"github.com/caduxl007/tatu/ui"
)

// DefaultRoots são as raízes de projetos escaneadas quando não há config.
var DefaultRoots = []string{
	"~/Projects", "~/GitHub", "~/dev", "~/src", "~/code", "~/www",
}

// Artifacts são os nomes de diretório procurados na descoberta.
// "build" e "dist" são permitidos SÓ com as proteções de .git/chaves,
// porque teoricamente podem conter arquivo autoral. O funil
// (core.PurgeRemove) só apaga os nomes de core.PurgeArtifactNames —
// acrescentar nomes aqui muda o que aparece, não o que pode ser apagado.
var Artifacts = core.PurgeArtifactNames()

// KeyPatterns: arquivo com um desses nomes dentro do artifact = protegido.
var KeyPatterns = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "id_x25519"}

// ConfigPath é o arquivo de raízes customizadas (um caminho por linha).
// Presente e legível = substitui DefaultRoots. Presente e ilegível = erro
// (fail-closed, mesma regra da whitelist).
func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tatu", "purge_roots")
}

// Roots resolve as raízes ativas.
func Roots() ([]string, error) {
	data, err := os.ReadFile(ConfigPath())
	if os.IsNotExist(err) {
		return DefaultRoots, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRootsUnreadable, err)
	}
	var roots []string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		roots = append(roots, line)
	}
	if len(roots) == 0 {
		return DefaultRoots, nil
	}
	if err := validateRoots(roots); err != nil {
		return nil, err
	}
	return roots, nil
}

// ErrRootsUnreadable é a sentinela de purge_roots existente mas ilegível
// (fail-closed: o purge aborta em vez de escanear raízes default).
var ErrRootsUnreadable = errors.New("purge roots unreadable")

// ErrUnsafeRoot é a sentinela de raiz ampla demais (~, /, ancestral do
// home, ~/Library, relativa): o purge aborta inteiro (ADR-016).
var ErrUnsafeRoot = errors.New("unsafe purge root")

// validateRoots recusa o conjunto se QUALQUER raiz for insegura — uma
// linha errada não vira "escaneia o resto" (mesma regra da whitelist).
func validateRoots(roots []string) error {
	for _, r := range roots {
		if err := core.ValidatePurgeRoot(r); err != nil {
			return fmt.Errorf("%w: %v — use pastas de projetos (ex.: ~/www)", ErrUnsafeRoot, err)
		}
	}
	return nil
}

// keyExtensions: chave privada/certificado com chave (minúsculas; o nome é
// comparado sem caixa). Qualquer um dentro do artifact = protegido.
var keyExtensions = []string{".pem", ".key", ".pfx", ".p12", ".jks", ".keystore", ".ppk", ".p8", ".mobileprovision"}

// Artifact é um candidato encontrado.
type Artifact struct {
	Project  string        `json:"project"` // raiz do projeto (~/…)
	Name     string        `json:"name"`    // node_modules, target…
	Path     string        `json:"path"`
	Size     int64         `json:"size"`
	Files    int64         `json:"files"`
	Idle     time.Duration `json:"idle"`
	Eligible bool          `json:"eligible"`
	Reason   string        `json:"reason,omitempty"` // por que não é elegível
}

// Discover escaneia as raízes configuradas (até maxDepth níveis)
// procurando artifacts. onProject é chamado ao terminar cada raiz.
// Cancelável via contexto (parcial honesto).
func Discover(ctx context.Context, olderThan time.Duration, onProject func(root string, found int)) ([]Artifact, error) {
	roots, err := Roots()
	if err != nil {
		return nil, err
	}
	return DiscoverRoots(ctx, roots, olderThan, onProject)
}

// DiscoverRoots é Discover com raízes injetadas (embutidores da lib).
func DiscoverRoots(ctx context.Context, roots []string, olderThan time.Duration, onProject func(root string, found int)) ([]Artifact, error) {
	if err := validateRoots(roots); err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-olderThan)
	var out []Artifact
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		r := expand(root)
		if _, err := os.Stat(r); err != nil {
			if onProject != nil {
				onProject(root, 0)
			}
			continue
		}
		found := 0
		walkArtifacts(ctx, r, maxDepth, func(dir string) {
			found++
			out = append(out, inspectArtifact(dir, cutoff))
		})
		if onProject != nil {
			onProject(root, found)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

const maxDepth = 6

// walkArtifacts desce até maxDepth procurando diretórios com nome de
// artifact; ao achar um, NÃO desce dentro dele (é o alvo inteiro).
func walkArtifacts(ctx context.Context, dir string, depth int, fn func(string)) {
	if depth <= 0 || ctx.Err() != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") && !isArtifact(e.Name()) {
			continue
		}
		if isArtifact(e.Name()) {
			fn(filepath.Join(dir, e.Name()))
			continue // não desce dentro do artifact
		}
		walkArtifacts(ctx, filepath.Join(dir, e.Name()), depth-1, fn)
	}
}

func isArtifact(name string) bool {
	for _, a := range Artifacts {
		if name == a {
			return true
		}
	}
	return false
}

func inspectArtifact(dir string, cutoff time.Time) Artifact {
	a := Artifact{
		Project: ui.TrimHome(filepath.Dir(dir)),
		Name:    filepath.Base(dir),
		Path:    dir,
	}
	// Proteções primeiro (mesmo sem medir tamanho). .git pode ser
	// diretório OU arquivo (worktree/submodule) — ambos contam como repo.
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		a.Reason = "contains .git (nested repo or worktree)"
		return a
	}
	if reason := hasKeyMaterial(dir); reason != "" {
		a.Reason = reason
		return a
	}
	if reason := missingProjectMarker(dir); reason != "" {
		a.Reason = reason
		return a
	}
	if reason := gitTracked(dir); reason != "" {
		a.Reason = reason
		return a
	}
	e := scan.Dir(dir)
	a.Size, a.Files = e.Size, e.Files
	if e.ModTime.IsZero() {
		a.Reason = "age unverifiable"
		return a
	}
	if e.Partial {
		a.Reason = "age unverifiable (unreadable subfolders)"
		return a
	}
	a.Idle = time.Since(e.ModTime)
	if !e.ModTime.Before(cutoff) {
		a.Reason = "active (younger than threshold)"
		return a
	}
	a.Eligible = true
	return a
}

// hasKeyMaterial procura chaves de deploy na raiz do artifact E no
// subnível imediato (padrão raso, barato — o que a documentação promete).
func hasKeyMaterial(dir string) string {
	if reason := keyFilesIn(dir); reason != "" {
		return reason
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if reason := keyFilesIn(filepath.Join(dir, e.Name())); reason != "" {
			return reason
		}
	}
	return ""
}

func keyFilesIn(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := strings.ToLower(e.Name()) // ID_RSA, server.PEM também contam
		for _, k := range KeyPatterns {
			// id_ed25519, id_ed25519.pub, id_ed25519_sk, id_rsa-cert.pub…
			if n == k || strings.HasPrefix(n, k+".") || strings.HasPrefix(n, k+"_") || strings.HasPrefix(n, k+"-") {
				return "contains deployment key: " + e.Name()
			}
		}
		for _, ext := range keyExtensions {
			if strings.HasSuffix(n, ext) {
				return "contains key material: " + e.Name()
			}
		}
	}
	return ""
}

// gitTimeout limita cada consulta ao git (repo enorme/travado = protegido).
const gitTimeout = 10 * time.Second

// gitTracked protege artifact com arquivo VERSIONADO no repo que o contém
// (dist/ commitado, vendor/ commitado): é conteúdo do repo, não lixo
// rebuildável (ADR-017). Sem repo acima → "". Git indisponível, com erro
// ou lento → protegido (não dá para provar que é seguro).
func gitTracked(dir string) string {
	parent := filepath.Dir(dir)
	if !insideGitRepo(parent) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	// -t marca cada arquivo: "H " versionado, "? " novo e NÃO ignorado
	// (trabalho não commitado). Ignorado pelo projeto = saída de build.
	args := append(append([]string{}, gitHardening...), "-C", parent,
		"ls-files", "-z", "-t", "--cached", "--others", "--exclude-standard", "--", filepath.Base(dir))
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = gitEnv(os.Environ())
	cmd.WaitDelay = time.Second // não espera neto segurando o pipe além do timeout
	out, err := cmd.Output()
	if err != nil {
		return fmt.Sprintf("git tracking unverifiable (%v)", err)
	}
	untracked := false
	for _, entry := range strings.Split(string(out), "\x00") {
		switch {
		case strings.HasPrefix(entry, "? "):
			untracked = true
		case entry != "":
			return "contains files tracked by git in the parent repo"
		}
	}
	if untracked {
		return "contains untracked files not ignored by the repo (uncommitted work)"
	}
	return ""
}

// projectMarkers: nomes GENÉRICOS só são artifact com o arquivo de projeto
// da ferramenta ao lado — senão `internal/build` (código Go), `dist` de um
// livro, `vendor` autoral seriam apagados para sempre (ADR-026).
// node_modules/.next/.turbo são específicos da ferramenta e não precisam.
var projectMarkers = map[string][]string{
	"build":  {"package.json", "build.gradle", "build.gradle.kts", "settings.gradle", "CMakeLists.txt", "pyproject.toml", "setup.py", "Makefile", "pubspec.yaml"},
	"dist":   {"package.json", "pyproject.toml", "setup.py", "Cargo.toml"},
	"target": {"Cargo.toml", "pom.xml", "build.sbt", "project.clj"},
	"vendor": {"go.mod", "composer.json", "Gemfile"},
	".build": {"Package.swift"},
}

func missingProjectMarker(dir string) string {
	markers, generic := projectMarkers[filepath.Base(dir)]
	if !generic {
		return ""
	}
	parent := filepath.Dir(dir)
	for _, m := range markers {
		if _, err := os.Stat(filepath.Join(parent, m)); err == nil {
			return ""
		}
	}
	return "no project file next to it (" + strings.Join(markers, ", ") + ")"
}

// gitHardening: o repo analisado NÃO é confiável (zip/tarball com .git/
// numa raiz de purge). Config de linha de comando vence a do repo:
// nenhum comando configurado pelo repo roda, nada é escrito (ADR-019).
var gitHardening = []string{
	"--no-optional-locks",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.untrackedCache=false",
}

// gitEnv remove todo GIT_* herdado (GIT_DIR/GIT_WORK_TREE de um hook ou
// IDE apontariam o ls-files para outro repo) e ignora config de sistema e
// global — só o repo e as flags acima decidem.
func gitEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+4)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
	)
}

// insideGitRepo procura .git (diretório ou arquivo de worktree/submodule)
// de dir para cima.
func insideGitRepo(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// Execute deleta permanentemente os artifacts elegíveis, via core.PurgeRemove
// (funil + oplog), contra as raízes ativas (Roots). Protegidos e ativos são
// pulados com motivo (nunca deletados). No limite da deleção as proteções
// e a idade são RE-checadas: o que mudou entre preview e execução é
// decidido pelo estado atual. Quem descobriu com DiscoverRoots usa
// ExecuteRoots com as mesmas raízes.
func Execute(arts []Artifact, olderThan time.Duration, log *core.OpLog) int64 {
	roots, err := Roots()
	if err != nil {
		for _, a := range arts {
			logSkip(log, a, err.Error())
		}
		return 0
	}
	return ExecuteRoots(arts, roots, olderThan, log)
}

// ExecuteRoots é Execute com raízes injetadas. Artifact é público (lib):
// fora das raízes, nome que não é artifact, symlink etc. são recusados e
// registrados no oplog — nunca engolidos.
func ExecuteRoots(arts []Artifact, roots []string, olderThan time.Duration, log *core.OpLog) int64 {
	if err := validateRoots(roots); err != nil {
		for _, a := range arts {
			logSkip(log, a, err.Error())
		}
		return 0
	}
	var total int64
	for _, a := range arts {
		if !a.Eligible {
			continue
		}
		if !underRoots(a.Path, roots) {
			logSkip(log, a, "fora das raízes de purge")
			continue
		}
		re := inspectArtifact(a.Path, time.Now().Add(-olderThan))
		if !re.Eligible {
			logSkip(log, a, "não elegível agora: "+re.Reason)
			continue // protegeu ou ativou desde o preview: fica
		}
		if err := core.PurgeRemove(a.Path, a.Size, log); err != nil {
			if !errors.Is(err, core.ErrPartialRemoval) { // parcial já foi registrado
				logSkip(log, a, err.Error())
			}
			continue
		}
		total += a.Size
	}
	return total
}

// underRoots: caminho canônico estritamente sob alguma raiz.
func underRoots(path string, roots []string) bool {
	if path != filepath.Clean(path) {
		return false
	}
	for _, root := range roots {
		r := filepath.Clean(expand(root))
		if strings.HasPrefix(path, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func logSkip(log *core.OpLog, a Artifact, reason string) {
	if log == nil {
		return
	}
	log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: a.Path, Bytes: a.Size, Reason: "refused: " + reason})
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}
