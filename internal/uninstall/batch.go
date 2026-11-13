package uninstall

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cadu/tatu/internal/core"
)

// SystemAppsRoots complementam AppsRoots para montar o conjunto de bundle
// IDs INSTALADOS na detecção de órfãos: um leftover de app do sistema não
// pode ser tratado como órfão só porque não está em /Applications.
var SystemAppsRoots = []string{"/System/Applications", "/Applications"}

// PlanMulti monta planos para vários apps (batch do picker interativo).
// O sibling guard vive aqui: se outra CÓPIA do mesmo bundle ID continua
// instalada, os dados pessoais são marcados como compartilhados e ficam.
type PlanMulti struct {
	Plans []*Plan `json:"plans"`
	// SharedData: bundle IDs com mais de uma cópia instalada; dados ficam.
	SharedData map[string]bool `json:"shared_data_bundle_ids,omitempty"`
	TotalBytes int64           `json:"total_bytes"`
}

// PlanMultiOf monta o batch para os bundle IDs dados. IDs desconhecidos
// geram um Plan com Refusal (o batch não morre por um item ruim).
func PlanMultiOf(bundleIDs []string, withData bool) *PlanMulti {
	return PlanMultiOfApps(ListApps(), bundleIDs, withData)
}

// PlanMultiOfApps é PlanMultiOf reusando uma listagem já feita (o picker
// já escaneou; re-escanear era a causa de segundos de tela congelada
// entre o enter e o prompt de confirmação).
func PlanMultiOfApps(apps []App, bundleIDs []string, withData bool) *PlanMulti {
	installed := map[string]int{}
	byID := map[string]App{}
	for _, a := range apps {
		installed[a.BundleID]++
		byID[a.BundleID] = a
	}
	pm := &PlanMulti{SharedData: map[string]bool{}}
	for _, id := range bundleIDs {
		a, ok := byID[id]
		if !ok {
			continue // desconhecido: o picker só oferece instalados
		}
		p := planForApp(a, withData)
		if withData && installed[id] > 1 {
			// Outra cópia continua usando prefs/Application Support/etc:
			// dado compartilhado fica (sibling guard).
			pm.SharedData[id] = true
			p.WithData = false
		}
		pm.Plans = append(pm.Plans, p)
		if p.Refusal == "" {
			pm.TotalBytes += p.BundleBytes
			if p.WithData {
				for _, lo := range p.Leftovers {
					pm.TotalBytes += lo.Size
				}
			}
		}
	}
	return pm
}

// Orphan é um leftover cujo app não está mais instalado.
type Orphan struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // cache/preference/data/container/log
	Size int64  `json:"size"`
}

// orphanRoots: onde procurar bundle-IDs órfãos. Matching continua EXATO:
// o nome do arquivo/diretório deve ser IGUAL ao bundle ID (ou <id>.plist,
// <id>.savedState).
var orphanRoots = []struct {
	dir, ext string
	kind     string
}{
	{"Library/Caches", "", "cache"},
	{"Library/Preferences", ".plist", "preference"},
	{"Library/Application Support", "", "data"},
	{"Library/Saved Application State", ".savedState", "container"},
	{"Library/WebKit", "", "container"},
	{"Library/Containers", "", "container"},
	{"Library/Logs", "", "log"},
}

// looksLikeBundleID: formato reverso com ≥3 labels (com.vendor.app), sem
// espaços. Não é matching de app — é o filtro de CANDIDATURA (evita varrer
// tudo). ≥3 labels corta nomes de arquivo como "default.store" e dirs
// nomeados por app ("Battle.net").
func looksLikeBundleID(name string) bool {
	if !strings.Contains(name, ".") || strings.ContainsAny(name, " /") {
		return false
	}
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
	}
	return true
}

// helperHints: sufixos/palavras de bundles AUXILIARES (updater, launcher,
// xpc…). Se o nome contém um deles, não é o bundle principal de um app —
// pode pertencer a app instalado (caso clássico: <app>.ShipIt do Squirrel).
// Pular é o lado seguro.
var helperHints = []string{
	"shipit", "updater", "update", "launcher", "helper", "widget",
	"plugin", "xpc", "service", "agent", "daemon", "cli", "extension",
}

func looksLikeHelperBundle(name string) bool {
	lower := strings.ToLower(name)
	for _, h := range helperHints {
		if strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

// installedPrefixGuard: se o nome do candidato TEM um bundle instalado
// como prefixo em fronteira de label (instalado com.microsoft.VSCode,
// candidato com.microsoft.VSCode.ShipIt), ele provavelmente pertence a um
// app presente → fica. Prefixo usado para RECUSAR, nunca para deletar —
// direção segura da regra anti vendor-prefix.
func installedPrefixGuard(name string, installed map[string]bool) bool {
	labels := strings.Split(name, ".")
	for i := len(labels) - 1; i > 0; i-- {
		if installed[strings.Join(labels[:i], ".")] {
			return true
		}
	}
	return false
}

// FindOrphans retorna leftovers de apps desinstalados, com todos os
// guardas: (a) bundle ID não pode estar instalado (AppsRoots + system);
// (b) prefixo com.apple.* nunca (regra do SAFETY — muito system daemon
// tem bundle ID sem app visível); (c) matching exato de nome;
// (d) ≥3 labels + não-helper + sem installed-prefix (guardas de
// falso positivo, sempre fechando na direção de não deletar).
// O caller decide preview/confirm; a remoção é SEMPRE via Lixeira.
func FindOrphans() []Orphan {
	installed := map[string]bool{}
	for _, root := range append(append([]string{}, AppsRoots...), SystemAppsRoots...) {
		for _, a := range listAppsIn(root) {
			installed[a.BundleID] = true
		}
	}
	home, _ := os.UserHomeDir()
	var out []Orphan
	for _, r := range orphanRoots {
		dir := filepath.Join(home, filepath.FromSlash(r.dir))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			base := name
			if r.ext != "" {
				if !strings.HasSuffix(name, r.ext) {
					continue
				}
				base = strings.TrimSuffix(name, r.ext)
			}
			if !looksLikeBundleID(base) || strings.HasPrefix(base, "com.apple.") {
				continue
			}
			if looksLikeHelperBundle(base) {
				continue
			}
			if installed[base] || installedPrefixGuard(base, installed) {
				continue
			}
			p := filepath.Join(dir, name)
			out = append(out, Orphan{Path: p, Kind: r.kind, Size: dirSize(p)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out
}

func dirSize(p string) int64 {
	var sz int64
	filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, ie := d.Info(); ie == nil {
				sz += info.Size()
			}
		}
		return nil
	})
	return sz
}

// ExecuteOrphans move leftovers órfãos para a Lixeira (nunca permanente)
// e registra cada ação no oplog. Falha em um item não para os demais.
func ExecuteOrphans(orphans []Orphan, dryRun bool, log *core.OpLog) (int64, []error) {
	var total int64
	var errs []error
	for _, o := range orphans {
		if dryRun {
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeDryRun, Action: "removed", Path: o.Path, Bytes: o.Size, Reason: "orphan"})
			}
			total += o.Size
			continue
		}
		if _, err := core.MoveToTrash(o.Path); err != nil {
			errs = append(errs, err)
			continue
		}
		total += o.Size
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: o.Path, Bytes: o.Size, Reason: "orphan"})
		}
	}
	return total, errs
}

// listAppsIn é ListApps restrito a uma raiz (reuso da detecção de órfãos).
func listAppsIn(root string) []App {
	var apps []App
	entries, err := os.ReadDir(expand(root))
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".app") {
			continue
		}
		path := filepath.Join(expand(root), e.Name())
		bundleID, executable, err := readInfoPlist(path)
		if err != nil {
			continue
		}
		apps = append(apps, App{
			Name: strings.TrimSuffix(e.Name(), ".app"), BundleID: bundleID,
			Executable: executable, Path: path, Running: isRunning(executable),
		})
	}
	return apps
}
