// Package clean define alvos de limpeza conhecidos como seguros e
// executa a limpeza através do funil seguro do package core.
package clean

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
)

// ErrWhitelistUnreadable é a sentinela de whitelist existente mas
// ilegível/malformada: a limpeza aborta (fail-closed). Consumidores da
// lib podem tratar com errors.Is.
var ErrWhitelistUnreadable = errors.New("whitelist unreadable")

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
	return PlanWithOpts(context.Background(), targets, Options{})
}

// Options parametriza plano e execução. OlderThan > 0 filtra por
// atividade: dentro de um target, só entra o que está idle há mais de
// OlderThan (mtime mais recente do subtree). Probe e AÇÃO usam o mesmo
// predicado — o que foi previsto é exatamente o que é apagado.
// WhitelistPath e HomeDir permitem embutir a lib sem depender do
// ambiente do processo hospedeiro.
type Options struct {
	OlderThan time.Duration
	// OnProgress(label string, e scan.Entry): running total por target.
	OnProgress func(label string, e scan.Entry)
	// WhitelistPath injeta o arquivo de whitelist (vazio = default do
	// usuário em ~/.config/tatu/whitelist).
	WhitelistPath string
	// HomeDir injeta o HOME para resolução de ~ (vazio = ambiente).
	HomeDir string
}

func (o Options) home() string {
	if o.HomeDir != "" {
		return o.HomeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

// whitelistPath: injetado, ou ~/.config/tatu/whitelist do home efetivo.
func (o Options) whitelistPath() string {
	if o.WhitelistPath != "" {
		return o.WhitelistPath
	}
	if o.HomeDir != "" {
		return filepath.Join(o.HomeDir, ".config", "tatu", "whitelist")
	}
	return WhitelistPath()
}

func (o Options) expand(p string) string {
	return expandHome(o.home(), p)
}

// PlanWithOpts é Plan com Options.
func PlanWithOpts(ctx context.Context, targets []Target, opts Options) ([]PlanItem, error) {
	// Sem home confiável não há whitelist localizável nem raiz válida:
	// a limpeza inteira para (fail-closed), em vez de "whitelist vazia".
	if _, err := core.SafeHome(opts.HomeDir); err != nil {
		return nil, err
	}
	wl, err := loadWhitelistAt(opts.whitelistPath(), opts.home())
	if err != nil {
		return nil, err
	}
	claims := nestedTargets(targets, opts.home())
	items := make([]PlanItem, 0, len(targets))
	for _, t := range targets {
		item := PlanItem{Target: t}
		if err := core.ValidateCleanPathIn(opts.home(), t.Path); err != nil {
			item.Error = "refused: " + err.Error()
			items = append(items, item)
			continue
		}
		if targetRootIsSymlink(opts.home(), t.Path) {
			item.Error = "refused: a pasta do alvo é um symlink (prévia e ação mediriam coisas diferentes)"
			items = append(items, item)
			continue
		}
		if wl.Matches(t.Path) {
			item.Whitelisted = true
			items = append(items, item)
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		root := opts.expand(t.Path)
		var e scan.Entry
		if opts.OlderThan > 0 {
			// Com idade, mede SÓ os filhos elegíveis (um walk) — o walk
			// completo do pai + refiltro era 2x o mesmo I/O.
			e = measureEligibleChildren(root, claims[t.ID], opts.OlderThan, opts.home(), func(running scan.Entry) {
				if opts.OnProgress != nil {
					opts.OnProgress(t.Label, running)
				}
			})
		} else {
			e = scan.DirWithSkipsProgress(ctx, root, claims[t.ID], func(running scan.Entry) {
				if opts.OnProgress != nil {
					opts.OnProgress(t.Label, running)
				}
			})
		}
		item.Size, item.Files = e.Size, e.Files
		item.ModTime = e.ModTime
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Size > items[j].Size })
	return items, nil
}

// targetRootIsSymlink: o WalkDir do plano não segue a raiz, o ReadDir da
// execução segue — com raiz symlink, prévia ≠ ação. Recusa nos dois lados.
func targetRootIsSymlink(home, p string) bool {
	fi, err := os.Lstat(expandHome(home, p))
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// measureEligibleChildren mede apenas os filhos diretos idle há mais de
// olderThan (um walk só). Arquivos na raiz do target contam pelo próprio
// mtime. onProgress recebe o acumulado por filho medido.
func measureEligibleChildren(root string, claims []string, olderThan time.Duration, home string, onProgress func(scan.Entry)) scan.Entry {
	cutoff := time.Now().Add(-olderThan)
	skip := make(map[string]struct{}, len(claims))
	for _, c := range claims {
		skip[expandHome(home, c)] = struct{}{}
	}
	out := scan.Entry{Path: root, IsDir: true}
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
		if de.IsDir() {
			if ce.Partial || !ce.ModTime.Before(cutoff) { // mesmo predicado da execução
				continue // ativo demais: fica
			}
		} else {
			if info, ierr := de.Info(); ierr == nil && !info.ModTime().Before(cutoff) {
				continue
			}
		}
		out.Size += ce.Size
		out.Files += ce.Files
		if ce.ModTime.After(out.ModTime) {
			out.ModTime = ce.ModTime
		}
		if onProgress != nil {
			onProgress(out)
		}
	}
	return out
}

// childEligible é o predicado COMPARTILHADO por preview e deleção:
// mesma regra nos dois lados da fronteira (probe e ação usam o mesmo
// padrão).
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
	return !e.Partial && e.ModTime.Before(cutoff) // parcial: idade não verificável
}

// nestedTargets indexa, para cada target, os FILHOS DIRETOS dele que contêm
// outro target (home injetável para embutidores). Quem é específico
// "reivindica" o subtree: o target amplo não mede nem limpa o que já tem
// dono — sem isso, ~/Library/Caches contaria (e limparia) Yarn/Google/Arc
// duas vezes. A reivindicação sobe até o filho direto: com um target em
// Caches/Google/Chrome, o amplo pula Google/ inteiro (plano e execução
// comparam filhos diretos; o caminho profundo deixava Google/ ser apagado
// com o Chrome dentro).
func nestedTargets(targets []Target, home string) map[string][]string {
	claims := make(map[string][]string)
	add := func(id, abs, inner string) {
		rel, err := filepath.Rel(abs, inner)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		child := filepath.Join(abs, strings.Split(rel, string(filepath.Separator))[0])
		for _, c := range claims[id] {
			if c == child {
				return
			}
		}
		claims[id] = append(claims[id], child)
	}
	logDir := core.OpLogDir(home)
	for _, t := range targets {
		abs := expandHome(home, t.Path)
		// o diretório do operations.log é "reivindicado" pelo próprio tatu:
		// ~/Library/Logs nunca o mede nem o limpa (ADR-027)
		add(t.ID, abs, logDir)
		for _, other := range targets {
			if other.ID != t.ID {
				add(t.ID, abs, expandHome(home, other.Path))
			}
		}
	}
	return claims
}

// Execute executa um plano. Toda deleção passa pelo core (oplog incluso).
// Retorna bytes liberados por item e o total.
func Execute(items []PlanItem, dryRun bool, log *core.OpLog) (int64, map[string]int64) {
	return ExecuteWithOpts(context.Background(), items, dryRun, log, Options{})
}

// ExecuteWithOpts é Execute com Options; a idade é RE-checada no limite
// da deleção (childEligible): o que envelheceu/ativou entre preview e
// execução é tratado pelo predicado, não pelo preview stale.
func ExecuteWithOpts(ctx context.Context, items []PlanItem, dryRun bool, log *core.OpLog, opts Options) (int64, map[string]int64) {
	targets := make([]Target, len(items))
	for i, it := range items {
		targets[i] = it.Target
	}
	claims := nestedTargets(targets, opts.home())

	home := opts.home()
	freed := map[string]int64{}
	var total int64

	// A whitelist é RELIDA no limite da ação (ADR-008/014): PlanItem é
	// público, e uma entrada pode ter sido adicionada entre a prévia e o
	// SIM. Ilegível agora = nada é apagado.
	wl, wlErr := loadWhitelistAt(opts.whitelistPath(), home)
	if wlErr != nil && !dryRun {
		for _, it := range items {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: "+wlErr.Error())
		}
		return 0, freed
	}
	for _, it := range items {
		if !it.Whitelisted && wlErr == nil && wl.Matches(it.Target.Path) {
			it.Whitelisted = true
		}
		switch {
		case it.Error != "":
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: "+it.Error)
			continue
		case it.Whitelisted:
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "whitelist")
			continue
		case dryRun:
			logAppendIn(log, home, it.Target, 0, core.ModeDryRun, "")
			total += it.Size
			continue
		}
		if err := ctx.Err(); err != nil {
			return total, freed
		}
		// Revalidação no limite da ação: PlanItem é público e pode ser
		// montado à mão; o funil decide, não o preview (ADR-014).
		if targetRootIsSymlink(home, it.Target.Path) {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: revalidação: pasta do alvo é um symlink")
			continue
		}
		if verr := core.ValidateCleanPathIn(home, it.Target.Path); verr != nil {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, "refused: revalidação: "+verr.Error())
			continue
		}
		n, err := cleanTarget(it.Target, claims[it.Target.ID], opts.OlderThan, home, log)
		if err != nil {
			logAppendIn(log, home, it.Target, 0, core.ModeSkipped, err.Error())
			continue
		}
		mode := core.ModePermanent
		if it.Target.Trash {
			mode = core.ModeTrash
		}
		logAppendIn(log, home, it.Target, n, mode, "")
		freed[it.Target.ID] = n
		total += n
	}
	return total, freed
}

// cleanTarget apaga (ou manda para a Lixeira, com Trash) o conteúdo
// elegível, preservando o diretório, os subtrees reivindicados e (com
// OlderThan) os filhos ativos demais. Os dois modos usam o MESMO laço e
// o mesmo predicado do plano: Trash não move a raiz inteira (levaria
// subtrees de outros targets e ignoraria a idade por filho).
func cleanTarget(t Target, claims []string, olderThan time.Duration, home string, log *core.OpLog) (int64, error) {
	root := expandHome(home, t.Path)
	whole := scan.DirWithSkips(root, claims)
	if whole.Size == 0 {
		return 0, nil
	}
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
		// Funil único: RemoveAll/Lixeira só existem dentro de core,
		// validados contra a allowlist no momento da ação (ADR-014).
		// Filho recusado (symlink para fora, permissão) é registrado e o
		// laço SEGUE: parar aqui escondia o que já tinha sido apagado.
		var err error
		if t.Trash {
			_, err = core.TrashCleanPathIn(home, child)
		} else {
			err = core.RemoveCleanPathIn(home, child)
		}
		if err != nil {
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: child,
					Reason: "refused: " + err.Error()})
			}
			continue
		}
		freed += ce.Size
	}
	return freed, nil
}

// logAppendIn registra contra o home efetivo (o injetado ou o do
// processo). Com home "" o ~ virava "/Library/…" no oplog.
func logAppendIn(log *core.OpLog, home string, t Target, n int64, mode core.OpMode, reason string) {
	if log == nil {
		return
	}
	log.Append(core.OpRecord{
		Mode:   mode,
		Action: actionFor(mode),
		Path:   expandHome(home, t.Path),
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
	home, _ := os.UserHomeDir()
	return expandHome(home, p)
}

// expandHome resolve ~ contra o home dado (injeção p/ lib).
func expandHome(home, p string) string {
	if len(p) > 1 && p[0] == '~' {
		return filepath.Join(home, p[1:])
	}
	return p
}
