// Package uninstall remove apps com seus leftovers, com evidência exata
// de bundle. Regras (ADR-010): matching exato por bundle ID ou nome
// exato do app — nunca vendor-prefix ou wildcard; tudo para a Lixeira;
// app em execução é recusado; Group Containers são pulados (compartilhados).
package uninstall

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/scan"
)

// AppsRoots são os únicos lugares onde bundles .app podem ser desinstalados.
// Variável (não const) para os testes rodarem herméticos — produção usa o default.
// Embutidores da lib podem injetar raízes via ListAppsInRoots.
var AppsRoots = []string{"/Applications", "~/Applications"}

// ErrAppNotFound é a sentinela de bundle ID ausente nas raízes de apps.
var ErrAppNotFound = errors.New("app not found")

// App é um bundle .app instalado.
type App struct {
	Name       string `json:"name"`
	BundleID   string `json:"bundle_id"`
	Executable string `json:"executable,omitempty"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Running    bool   `json:"running"`
}

// LeftoverKind classifica o arquivo órfão ligado ao app.
type LeftoverKind string

const (
	LeftoverData      LeftoverKind = "data"       // Application Support
	LeftoverCache     LeftoverKind = "cache"      // Caches
	LeftoverPref      LeftoverKind = "preference" // Preferences
	LeftoverLog       LeftoverKind = "log"        // Logs
	LeftoverContainer LeftoverKind = "container"  // Containers/WebKit/SavedState
)

// Leftover é um caminho ligado ao app por evidência exata.
type Leftover struct {
	Path     string       `json:"path"`
	Kind     LeftoverKind `json:"kind"`
	Size     int64        `json:"size"`
	Evidence string       `json:"evidence"` // "bundle-id" | "app-name"
}

// readInfoPlist converte para XML (via plutil; nunca parsear saída de
// `plutil -p`, que é instável) e extrai bundle ID e executable.
// Decoder sequencial: chave atual captura o PRÓXIMO <string>, sem
// depender de alinhamento de índices entre listas paralelas.
func readInfoPlist(appPath string) (bundleID, executable string, err error) {
	return readInfoPlistFile(filepath.Join(appPath, "Contents", "Info.plist"))
}

// readInfoPlistFile lê um Info.plist em qualquer caminho (apps de iOS no
// Mac guardam o deles em Wrapper/<nome>.app/Info.plist).
func readInfoPlistFile(plistPath string) (bundleID, executable string, err error) {
	if _, statErr := os.Stat(plistPath); statErr != nil {
		return "", "", fmt.Errorf("sem Info.plist: %w", statErr)
	}
	out, err := exec.Command("plutil", "-convert", "xml1", "-o", "-", plistPath).Output()
	if err != nil {
		return "", "", fmt.Errorf("plutil: %w", err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(out)))
	// Só o dict RAIZ conta: plutil ordena chaves, e um CFBundleIdentifier
	// de dict aninhado (NSExtension…) vinha depois e vencia o do topo.
	// depth = profundidade de dict; a chave do topo vale só se o PRÓXIMO
	// elemento for <string> (array/dict/bool consomem a chave).
	depth := 0
	currentKey := ""
	for {
		tok, terr := dec.Token()
		if terr != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case t.Name.Local == "key" && depth == 1 && currentKey == "":
				var k string
				if dec.DecodeElement(&k, &t) == nil {
					currentKey = k
				}
			case t.Name.Local == "string" && depth == 1 && currentKey != "":
				var v string
				if dec.DecodeElement(&v, &t) == nil {
					switch currentKey {
					case "CFBundleIdentifier":
						bundleID = v
					case "CFBundleExecutable":
						executable = v
					}
				}
				currentKey = ""
			default:
				if depth == 1 {
					currentKey = "" // valor não-string da chave do topo
				}
				if t.Name.Local == "dict" {
					depth++
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				depth--
			}
		}
	}
	if bundleID == "" {
		return "", "", fmt.Errorf("sem CFBundleIdentifier no Info.plist")
	}
	return bundleID, executable, nil
}

// ListApps retorna os apps instalados nos AppsRoots.
// Apps sem Info.plist válido são pulados (não são desinstaláveis com
// segurança). Os bundles são medidos em PARALELO (bounded): 47 apps
// serializados custavam ~10s; o walk é I/O de metadados, paraleliza bem.
func ListApps() []App {
	return ListAppsInRoots(context.Background(), AppsRoots)
}

// ListAppsInRoots é ListApps com contexto e raízes injetados (lib):
// cancelável, e sem depender do package var.
func ListAppsInRoots(ctx context.Context, roots []string) []App {
	return listApps(ctx, roots, true)
}

// installedBundleIDs é o inventário LEVE (só Info.plist, sem medir
// bundles nem ler a lista de processos) usado para decidir órfãos — no
// FindOrphans e de novo no limite da ação do ExecuteOrphans.
func installedBundleIDs(ctx context.Context, roots []string) map[string]bool {
	installed := map[string]bool{}
	for _, id := range inventoryBundleIDs(ctx, roots) {
		installed[strings.ToLower(id)] = true // APFS/LaunchServices: caixa não distingue app
	}
	for _, id := range SpotlightBundleIDs() {
		installed[strings.ToLower(id)] = true
	}
	return installed
}

// inventoryDepth: quantos níveis de pasta (não-.app) descer nas raízes —
// /Applications/Setapp, /Applications/Utilities, pastas do usuário.
const inventoryDepth = 3

// inventoryBundleIDs varre as raízes recursivamente (sem entrar em .app)
// e lê o bundle ID de cada app — inclusive apps de iOS no Mac, que não têm
// Contents/ e guardam o Info.plist em Wrapper/<nome>.app/.
func inventoryBundleIDs(ctx context.Context, roots []string) []string {
	var plists []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil || ctx.Err() != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if !e.IsDir() {
				continue
			}
			if strings.HasSuffix(e.Name(), ".app") {
				plists = append(plists, filepath.Join(p, "Contents", "Info.plist"))
				if wrapped, _ := filepath.Glob(filepath.Join(p, "Wrapper", "*.app", "Info.plist")); len(wrapped) > 0 {
					plists = append(plists, wrapped...)
				}
				continue
			}
			if depth > 1 {
				walk(p, depth-1)
			}
		}
	}
	for _, r := range roots {
		walk(expand(r), inventoryDepth)
	}

	ids := make([]string, len(plists))
	sem := make(chan struct{}, maxParallel())
	var wg sync.WaitGroup
	for i, pl := range plists {
		wg.Add(1)
		go func(i int, pl string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if id, _, err := readInfoPlistFile(pl); err == nil {
				ids[i] = id
			}
		}(i, pl)
	}
	wg.Wait()
	return ids
}

// SpotlightBundleIDs consulta o LaunchServices/Spotlight por apps em
// QUALQUER lugar (outro volume, ~/Downloads). Soma ao inventário — nunca é
// a única fonte (Spotlight pode estar desligado). Variável para testes.
var SpotlightBundleIDs = spotlightBundleIDs

func spotlightBundleIDs() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	paths, err := exec.CommandContext(ctx, "mdfind", "-0", "kMDItemContentType == 'com.apple.application-bundle'").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, p := range strings.Split(string(paths), "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return nil
	}
	// um único mdls para todos: valores separados por NUL
	args := append([]string{"-name", "kMDItemCFBundleIdentifier", "-raw", "-nullMarker", ""}, files...)
	out, err := exec.CommandContext(ctx, "mdls", args...).Output()
	if err != nil {
		return nil
	}
	var ids []string
	for _, id := range strings.Split(string(out), "\x00") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// listApps lista bundles com Info.plist válido; measure=false pula a
// medição de tamanho e o estado de execução.
func listApps(ctx context.Context, roots []string, measure bool) []App {
	var procs processSnapshot
	if measure {
		procs = takeSnapshot()
	}

	type slot struct {
		rootIdx int
		app     App
		ok      bool
	}
	var candidates []struct {
		rootIdx int
		path    string
	}
	for ri, root := range roots {
		entries, err := os.ReadDir(expand(root))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".app") {
				candidates = append(candidates, struct {
					rootIdx int
					path    string
				}{ri, filepath.Join(expand(root), e.Name())})
			}
		}
	}

	slots := make([]slot, len(candidates))
	sem := make(chan struct{}, maxParallel())
	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(i int, c struct {
			rootIdx int
			path    string
		}) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			sem <- struct{}{}
			defer func() { <-sem }()
			bundleID, executable, err := readInfoPlist(c.path)
			if err != nil {
				return // sem evidência de bundle: não é desinstalável
			}
			var size int64
			if measure {
				size = scan.Dir(c.path).Size
			}
			slots[i] = slot{c.rootIdx, App{
				Name:       strings.TrimSuffix(filepath.Base(c.path), ".app"),
				BundleID:   bundleID,
				Executable: executable,
				Path:       c.path,
				Size:       size,
				Running:    measure && procs.running(c.path, executable),
			}, true}
		}(i, c)
	}
	wg.Wait()

	var apps []App
	for _, s := range slots { // ordem estável: raízes na ordem declarada
		if s.ok {
			apps = append(apps, s.app)
		}
	}
	return apps
}

// ProcessPaths lista o caminho do executável de cada processo (`ps -axo
// comm=` no macOS dá o caminho completo). Variável para testes herméticos.
var ProcessPaths = func() ([]string, error) {
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

// processSnapshot: a lista de processos lida UMA vez por operação.
type processSnapshot struct {
	paths []string
	err   error
}

func takeSnapshot() processSnapshot {
	paths, err := ProcessPaths()
	return processSnapshot{paths, err}
}

// running é fail-closed: lista indisponível = "pode estar rodando". Conta
// qualquer processo executando de DENTRO do bundle (helpers, login items,
// app sem CFBundleExecutable) e, por compatibilidade, o executável pelo
// nome exato (igualdade de string, nunca regex — o bundle controla o nome).
func (ps processSnapshot) running(appPath, executable string) bool {
	if ps.err != nil {
		return true
	}
	for _, p := range ps.paths {
		if executable != "" && filepath.Base(p) == executable {
			return true
		}
		if underFold(p, appPath) {
			return true
		}
	}
	return false
}

// underFold: p está sob dir, sem caixa. Caminhos do `ps` e dos bundles já
// são canônicos — dispensa o os.Stat por ancestral do core.PathWithin
// (centenas de processos × cada app).
func underFold(p, dir string) bool {
	dir = strings.TrimSuffix(dir, "/") + "/"
	return len(p) >= len(dir) && strings.EqualFold(p[:len(dir)], dir)
}

// leftoverCandidates define onde procurar e com qual evidência.
// Sempre nome/ID EXATO; nada de prefixo de vendor.
type candidate struct {
	dir      string
	suffix   string // sufixo do nome do arquivo/diretório
	kind     LeftoverKind
	byBundle bool // true = casa com bundle ID; senão casa com nome do app
}

// safeComponent: bundle ID e nome do app vêm de dados do PRÓPRIO app
// (Info.plist, nome do arquivo .app) e viram nome de arquivo nas raízes
// de leftovers. Precisam ser exatamente UM componente de caminho — sem
// "/", sem "." / "..", não vazio — senão "../../Documents" vira
// ~/Documents (ADR-015).
func safeComponent(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\x00")
}

// candidatesFor devolve os leftovers que existem no disco.
func candidatesFor(app App) []Leftover {
	var out []Leftover
	for _, c := range candidatePaths(app) {
		if _, err := os.Stat(c.Path); err != nil {
			continue
		}
		c.Size = scan.Dir(c.Path).Size
		out = append(out, c)
	}
	return out
}

// candidatePaths são TODOS os caminhos de leftover que a evidência exata
// do app permite (existindo ou não). É a mesma fonte para o plano e para a
// revalidação no Execute. Bundle ID ou nome inseguro → nenhum candidato.
func candidatePaths(app App) []Leftover {
	home := expand("~")
	name := app.Name
	id := app.BundleID
	if !safeComponent(name) || !safeComponent(id) {
		return nil
	}
	cands := []candidate{
		{dir: "Library/Application Support", suffix: name, kind: LeftoverData},
		{dir: "Library/Application Support", suffix: id, kind: LeftoverData, byBundle: true},
		{dir: "Library/Caches", suffix: id, kind: LeftoverCache, byBundle: true},
		{dir: "Library/Caches", suffix: name, kind: LeftoverCache},
		{dir: "Library/Preferences", suffix: id + ".plist", kind: LeftoverPref, byBundle: true},
		{dir: "Library/Logs", suffix: name, kind: LeftoverLog},
		{dir: "Library/Saved Application State", suffix: id + ".savedState", kind: LeftoverContainer, byBundle: true},
		{dir: "Library/WebKit", suffix: id, kind: LeftoverContainer, byBundle: true},
		{dir: "Library/Containers", suffix: id, kind: LeftoverContainer, byBundle: true},
	}
	var out []Leftover
	for _, c := range cands {
		ev := "app-name"
		if c.byBundle {
			ev = "bundle-id"
		}
		out = append(out, Leftover{
			Path:     filepath.Join(home, c.dir, c.suffix),
			Kind:     c.kind,
			Evidence: ev,
		})
	}
	return out
}

// Plan é o plano de uninstall revisável.
type Plan struct {
	App         App        `json:"app"`
	Refusal     string     `json:"refusal,omitempty"` // motivo de recusa (running, system...)
	BundleBytes int64      `json:"bundle_bytes"`
	Leftovers   []Leftover `json:"leftovers"`
	// WithData: quando true, leftovers também entram na remoção.
	WithData bool `json:"with_data"`
}

// PlanUninstall monta o plano para um bundle ID.
func PlanUninstall(bundleID string, withData bool) (*Plan, error) {
	apps := ListApps()
	for _, a := range apps {
		if a.BundleID == bundleID {
			// mesmo caminho do batch: sibling guard vale para TODO --with-data
			return PlanMultiOfApps(apps, []string{bundleID}, withData).Plans[0], nil
		}
	}
	return nil, fmt.Errorf("%w: bundle ID %q não está em %s", ErrAppNotFound, bundleID, strings.Join(AppsRoots, ", "))
}

// planForApp monta o plano a partir de um App já listado (sem re-escanear).
func planForApp(a App, withData bool) *Plan {
	p := &Plan{App: a, BundleBytes: a.Size, WithData: withData}
	if a.Running {
		p.Refusal = "app (ou um processo de dentro dele) está em execução, ou não deu para verificar — feche-o antes de desinstalar"
	}
	if !strings.HasSuffix(a.Path, ".app") || !underAppsRoot(a.Path) {
		p.Refusal = "bundle fora das raízes de apps conhecidas"
	}
	if !safeComponent(a.BundleID) || !safeComponent(a.Name) {
		p.Refusal = fmt.Sprintf("bundle ID %q ou nome %q não é um nome de arquivo seguro (vazio, \"..\" ou com \"/\") — remova o app manualmente pelo Finder", a.BundleID, a.Name)
	}
	p.Leftovers = candidatesFor(a)
	return p
}

// underAppsRoot: o bundle é filho DIRETO de uma raiz de apps (o mesmo
// formato que ListApps produz), em caminho já limpo (sem ".." no meio).
func underAppsRoot(path string) bool {
	if path != filepath.Clean(path) {
		return false
	}
	for _, root := range AppsRoots {
		if filepath.Dir(path) == expand(root) {
			return true
		}
	}
	return false
}

// validateForExecute revalida o plano no limite da ação: Plan é público
// (lib) e pode ser montado à mão — o funil decide, não quem montou
// (ADR-014/015). Bundle = filho direto de AppsRoots, com o bundle ID e o
// nome que o plano diz, e não rodando agora; cada leftover = um dos
// caminhos de evidência exata do próprio app. Recusa antes de mover
// qualquer coisa.
func validateForExecute(p *Plan) error {
	if !strings.HasSuffix(p.App.Path, ".app") || !underAppsRoot(p.App.Path) {
		return fmt.Errorf("bundle %q fora das raízes de apps conhecidas", p.App.Path)
	}
	// O plano é foto antiga: o app pode ter sido aberto durante o picker
	// ou o prompt de confirmação. Lê o executável do bundle AGORA (não o
	// do plano) e a lista de processos AGORA.
	bundleID, executable, err := readInfoPlist(p.App.Path)
	if err != nil {
		return fmt.Errorf("bundle %q sem evidência legível: %w", p.App.Path, err)
	}
	// Os leftovers são derivados de BundleID/Name do plano: eles têm que
	// ser os do bundle no disco, senão um plano forjado leva os dados de
	// outro app.
	if bundleID != p.App.BundleID || strings.TrimSuffix(filepath.Base(p.App.Path), ".app") != p.App.Name {
		return fmt.Errorf("plano não confere com o bundle no disco (%q, %q)", bundleID, filepath.Base(p.App.Path))
	}
	if takeSnapshot().running(p.App.Path, executable) {
		return fmt.Errorf("%s passou a rodar depois do plano — feche-o antes de desinstalar", p.App.Name)
	}
	if !p.WithData {
		return nil
	}
	allowed := map[string]bool{}
	for _, c := range candidatePaths(p.App) {
		allowed[c.Path] = true
	}
	for _, lo := range p.Leftovers {
		if !allowed[lo.Path] {
			return fmt.Errorf("leftover %q não é evidência exata de %q", lo.Path, p.App.BundleID)
		}
	}
	return nil
}

// Execute move o bundle e (se WithData) os leftovers para a Lixeira.
// Tudo reversível; toda ação logada.
func Execute(p *Plan, dryRun bool, log *core.OpLog) (int64, error) {
	refusal := p.Refusal
	if refusal == "" {
		if err := validateForExecute(p); err != nil {
			refusal = "revalidação: " + err.Error()
		}
	}
	if refusal != "" {
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: p.App.Path, Reason: "refused: " + refusal})
		}
		return 0, fmt.Errorf("uninstall recusado: %s", refusal)
	}
	var total int64
	if dryRun {
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeDryRun, Action: "removed", Path: p.App.Path, Bytes: p.BundleBytes})
		}
		return p.BundleBytes, nil
	}
	if _, err := core.MoveToTrash(p.App.Path); err != nil {
		return 0, fmt.Errorf("bundle para lixeira: %w", err)
	}
	total += p.BundleBytes
	if log != nil {
		log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: p.App.Path, Bytes: p.BundleBytes})
	}
	if p.WithData {
		for _, lo := range p.Leftovers {
			if _, err := core.MoveToTrash(lo.Path); err != nil {
				return total, fmt.Errorf("leftover %s: %w", lo.Path, err)
			}
			total += lo.Size
			if log != nil {
				log.Append(core.OpRecord{Mode: core.ModeTrash, Action: "removed", Path: lo.Path, Bytes: lo.Size, Reason: "leftover:" + lo.Evidence})
			}
		}
	}
	return total, nil
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// maxParallel limita os workers de medição: CPUs disponíveis, teto 12
// (walk é I/O de metadados; mais que isso não ajuda e pesa o sistema).
func maxParallel() int {
	n := runtime.NumCPU()
	if n > 12 {
		return 12
	}
	if n < 2 {
		return 2
	}
	return n
}
