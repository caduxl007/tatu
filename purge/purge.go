// Package purge encontra artefatos rebuildáveis de projetos (node_modules,
// target, dist…) com regra de idade. Proteções (ADR-011): artifact com
// .git aninhado, chave de deploy ou idade não verificável NUNCA é
// candidato. Idade = atividade mais recente dentro do artifact (scan.Entry.ModTime).
package purge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cadu/tatu/core"
	"github.com/cadu/tatu/scan"
	"github.com/cadu/tatu/ui"
)

// DefaultRoots são as raízes de projetos escaneadas quando não há config.
var DefaultRoots = []string{
	"~/Projects", "~/GitHub", "~/dev", "~/src", "~/code", "~/www",
}

// Artifacts são os nomes de diretório considerados rebuildáveis.
// "build" e "dist" são permitidos SÓ com as proteções de .git/chaves,
// porque teoricamente podem conter arquivo autoral.
var Artifacts = []string{"node_modules", "target", "dist", "build", ".build", ".next", ".turbo", "vendor"}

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
	return roots, nil
}

// ErrRootsUnreadable é a sentinela de purge_roots existente mas ilegível
// (fail-closed: o purge aborta em vez de escanear raízes default).
var ErrRootsUnreadable = errors.New("purge roots unreadable")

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
	e := scan.Dir(dir)
	a.Size, a.Files = e.Size, e.Files
	if e.ModTime.IsZero() {
		a.Reason = "age unverifiable"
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
		n := e.Name()
		for _, k := range KeyPatterns {
			if n == k || n == k+".pub" {
				return "contains deployment key: " + n
			}
		}
		if strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".key") || strings.HasSuffix(n, ".pfx") {
			return "contains key material: " + n
		}
	}
	return ""
}

// Execute deleta permanentemente os artifacts elegíveis, via core.PurgeRemove
// (funil + oplog). Protegidos e ativos são pulados com motivo (nunca
// deletados). No limite da deleção as proteções e a idade são RE-checadas:
// o que mudou entre preview e execução é decidido pelo estado atual.
func Execute(arts []Artifact, olderThan time.Duration, log *core.OpLog) int64 {
	var total int64
	for _, a := range arts {
		if !a.Eligible {
			continue
		}
		re := inspectArtifact(a.Path, time.Now().Add(-olderThan))
		if !re.Eligible {
			continue // protegeu ou ativou desde o preview: fica
		}
		if err := core.PurgeRemove(a.Path, a.Size, log); err != nil {
			continue
		}
		total += a.Size
	}
	return total
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}
