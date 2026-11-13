// Package clean define alvos de limpeza conhecidos como seguros e
// executa a limpeza através do funil seguro do package core.
package clean

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cadu/tatu/internal/core"
	"github.com/cadu/tatu/internal/scan"
)

var _ = core.ErrProtectedPath // garante dependência explícita do contrato core

// Kind agrupa alvos por categoria (para UI agrupar).
type Kind string

const (
	KindUserCache Kind = "user-cache"
	KindLogs      Kind = "logs"
	KindDevCache  Kind = "dev-cache"
	KindTrash     Kind = "trash"
	KindBrowser   Kind = "browser"
)

// Target é uma unidade de limpeza. Remove apaga o conteúdo do diretório,
// mantendo o próprio diretório (comportamento padrão de cache).
type Target struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`
	Path  string `json:"path"` // pode usar ~
	// Trash: se true, roteia para a Lixeira em vez de apagar permanentemente.
	Trash bool `json:"trash"`
}

// DefaultTargets retorna a lista de alvos seguros. Cada um é rebuildável
// (cache/gerado) ou vai para a Lixeira; nenhum é dado autoral do usuário.
// Dados de usuário que PARECEM cache são recusados por design — ex.:
// ~/.ollama/models são modelos que o usuário baixou de propósito.
// Priorização por uso real medido (ADR-009): Yarn, pnpm, Playwright,
// Xcode DerivedData são os maiores vencedores de espaço em máquinas dev.
func DefaultTargets() []Target {
	return []Target{
		{ID: "user-cache", Kind: KindUserCache, Label: "User app cache", Path: "~/Library/Caches"},
		{ID: "xcode-derived", Kind: KindDevCache, Label: "Xcode DerivedData", Path: "~/Library/Developer/Xcode/DerivedData"},
		{ID: "yarn-cache", Kind: KindDevCache, Label: "Yarn cache", Path: "~/Library/Caches/Yarn"},
		{ID: "pnpm-store", Kind: KindDevCache, Label: "pnpm store", Path: "~/Library/pnpm/store"},
		{ID: "playwright", Kind: KindDevCache, Label: "Playwright browsers", Path: "~/Library/Caches/ms-playwright"},
		{ID: "chrome-cache", Kind: KindBrowser, Label: "Chrome cache", Path: "~/Library/Caches/Google"},
		{ID: "arc-cache", Kind: KindBrowser, Label: "Arc cache", Path: "~/Library/Caches/Arc"},
		{ID: "user-logs", Kind: KindLogs, Label: "User app logs", Path: "~/Library/Logs"},
		{ID: "npm-cache", Kind: KindDevCache, Label: "npm cache", Path: "~/Library/Caches/npm"},
		{ID: "go-cache", Kind: KindDevCache, Label: "Go build cache", Path: "~/Library/Caches/go-build"},
		{ID: "homebrew-cache", Kind: KindDevCache, Label: "Homebrew downloads", Path: "~/Library/Caches/Homebrew"},
	}
}

// PlanItem é um alvo medido, pronto para revisão (o que o --dry-run mostra).
type PlanItem struct {
	Target      Target    `json:"target"`
	Size        int64     `json:"size"`
	Files       int64     `json:"files"`
	ModTime     time.Time `json:"mod_time,omitempty"` // atividade mais recente do que entra
	Error       string    `json:"error,omitempty"`
	Whitelisted bool      `json:"whitelisted,omitempty"`
}

// Plan mede todos os alvos e retorna o plano revisável.
// Fail-closed: carrega a whitelist do usuário aqui dentro — se ela existe
// mas está ilegível, Plan falha e nenhuma limpeza acontece, por CLI ou app.
func Plan(targets []Target) ([]PlanItem, error) {
	return PlanWithOpts(targets, Options{})
}

// PlanWithOpts parametriza plano e execução. OlderThan > 0 filtra por
// atividade: dentro de um target, só entra o que está idle há mais de
// OlderThan (mtime mais recente do subtree). Probe e AÇÃO usam o mesmo
// predicado — o que foi previsto é exatamente o que é apagado.
type Options struct {
	OlderThan time.Duration
	// OnProgress(label string, e scan.Entry): running total por target.
	OnProgress func(label string, e scan.Entry)
}

// PlanWithOpts é Plan com Options.
func PlanWithOpts(targets []Target, opts Options) ([]PlanItem, error) {
	wl, err := LoadWhitelist()
	if err != nil {
		return nil, err
	}
	claims := nestedTargets(targets)
	items := make([]PlanItem, 0, len(targets))
	for _, t := range targets {
		item := PlanItem{Target: t}
		if err := core.ValidateCleanPath(t.Path); err != nil {
			item.Error = "refused: " + err.Error()
			items = append(items, item)
			continue
		}
		if wl.Matches(t.Path) {
			item.Whitelisted = true
			items = append(items, item)
			continue
		}
		e := scan.DirWithSkipsProgress(expand(t.Path), claims[t.ID], func(running scan.Entry) {
			if opts.OnProgress != nil {
				opts.OnProgress(t.Label, running)
			}
		})
		if opts.OlderThan > 0 {
			e = ageFiltered(expand(t.Path), e, claims[t.ID], opts.OlderThan)
		}
		item.Size, item.Files = e.Size, e.Files
		item.ModTime = e.ModTime
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Size > items[j].Size })
	return items, nil
}

// ageFiltered recalcula o tamanho do target contando apenas os filhos
// diretos idle há mais de olderThan. Arquivos na raiz do target contam
// pelo próprio mtime.
func ageFiltered(root string, whole scan.Entry, claims []string, olderThan time.Duration) scan.Entry {
	cutoff := time.Now().Add(-olderThan)
	skip := make(map[string]struct{}, len(claims))
	for _, c := range claims {
		skip[c] = struct{}{}
	}
	out := scan.Entry{Path: whole.Path, IsDir: true}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, de := range entries {
		child := filepath.Join(root, de.Name())
		if _, ok := skip[child]; ok {
			continue
		}
		ce := scan.Dir(child)
		if de.IsDir() && !ce.ModTime.Before(cutoff) {
			continue // ativo demais: fica
		}
		if !de.IsDir() {
			if info, err := de.Info(); err == nil && !info.ModTime().Before(cutoff) {
				continue
			}
		}
		out.Size += ce.Size
		out.Files += ce.Files
		if ce.ModTime.After(out.ModTime) {
			out.ModTime = ce.ModTime
		}
	}
	return out
}

// childEligible é o predicado COMPARTILHADO por preview e deleção:
// mesma regra nos dois lados da fronteira: probe e ação usam o
// mesmo padrão).
func childEligible(root, child string, olderThan time.Duration) bool {
	if olderThan <= 0 {
		return true
	}
	cutoff := time.Now().Add(-olderThan)
	info, err := os.Stat(child)
	if err != nil {
		return false // não consegue verificar: não deleta
	}
	if !info.IsDir() {
		return info.ModTime().Before(cutoff)
	}
	e := scan.Dir(child)
	return e.ModTime.Before(cutoff)
}

// nestedTargets indexa, para cada target, os caminhos absolutos dos
// outros targets aninhados sob ele. Quem é específico "reivindica" o
// subtree: o target amplo não mede nem limpa o que já tem dono — sem
// isso, ~/Library/Caches contaria (e limparia) Yarn/Google/Arc duas vezes.
func nestedTargets(targets []Target) map[string][]string {
	claims := make(map[string][]string)
	for _, t := range targets {
		abs := expand(t.Path)
		for _, other := range targets {
			if other.ID == t.ID {
				continue
			}
			oabs := expand(other.Path)
			if strings.HasPrefix(oabs, abs+string(filepath.Separator)) {
				claims[t.ID] = append(claims[t.ID], oabs)
			}
		}
	}
	return claims
}

// Execute executa um plano. Toda deleção passa pelo core (oplog incluso).
// Retorna bytes liberados por item e o total.
func Execute(items []PlanItem, dryRun bool, log *core.OpLog) (int64, map[string]int64) {
	return ExecuteWithOpts(items, dryRun, log, Options{})
}

// ExecuteWithOpts é Execute com Options; a idade é RE-checada no limite
// da deleção (childEligible): o que envelheceu/ativou entre preview e
// execução é tratado pelo predicado, não pelo preview stale.
func ExecuteWithOpts(items []PlanItem, dryRun bool, log *core.OpLog, opts Options) (int64, map[string]int64) {
	targets := make([]Target, len(items))
	for i, it := range items {
		targets[i] = it.Target
	}
	claims := nestedTargets(targets)

	freed := map[string]int64{}
	var total int64
	for _, it := range items {
		switch {
		case it.Error != "":
			logAppend(log, it.Target, 0, core.ModeSkipped, "refused: "+it.Error)
			continue
		case it.Whitelisted:
			logAppend(log, it.Target, 0, core.ModeSkipped, "whitelist")
			continue
		case dryRun:
			logAppend(log, it.Target, 0, core.ModeDryRun, "")
			total += it.Size
			continue
		}
		n, err := cleanTarget(it.Target, claims[it.Target.ID], opts.OlderThan)
		if err != nil {
			logAppend(log, it.Target, 0, core.ModeSkipped, err.Error())
			continue
		}
		mode := core.ModePermanent
		if it.Target.Trash {
			mode = core.ModeTrash
		}
		logAppend(log, it.Target, n, mode, "")
		freed[it.Target.ID] = n
		total += n
	}
	return total, freed
}

func cleanTarget(t Target, claims []string, olderThan time.Duration) (int64, error) {
	root := expand(t.Path)
	whole := scan.DirWithSkips(root, claims)
	if whole.Size == 0 {
		return 0, nil
	}
	if t.Trash {
		if olderThan > 0 && !childEligible(filepath.Dir(root), root, olderThan) {
			return 0, nil // ativo demais: fica
		}
		if _, err := core.MoveToTrash(root); err != nil {
			return 0, fmt.Errorf("trash: %w", err)
		}
		return whole.Size, nil
	}
	// Apaga o conteúdo elegível, preserva o diretório, os subtrees
	// reivindicados e (com OlderThan) os filhos ativos demais.
	skip := make(map[string]struct{}, len(claims))
	for _, c := range claims {
		skip[c] = struct{}{}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	var freed int64
	for _, de := range entries {
		child := filepath.Join(root, de.Name())
		if _, ok := skip[child]; ok {
			continue
		}
		if !childEligible(root, child, olderThan) {
			continue
		}
		ce := scan.Dir(child)
		if err := os.RemoveAll(child); err != nil {
			return freed, err // parcial: reporta o que liberou
		}
		freed += ce.Size
	}
	return freed, nil
}

func logAppend(log *core.OpLog, t Target, n int64, mode core.OpMode, reason string) {
	if log == nil {
		return
	}
	log.Append(core.OpRecord{
		Mode:   mode,
		Action: actionFor(mode),
		Path:   expand(t.Path),
		Bytes:  n,
		Reason: reason,
	})
}

func actionFor(m core.OpMode) string {
	switch m {
	case core.ModeSkipped:
		return "kept"
	default:
		return "removed"
	}
}

func expand(p string) string {
	if len(p) > 1 && p[0] == '~' {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}
