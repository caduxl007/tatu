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

	"github.com/cadu/tatu/core"
	"github.com/cadu/tatu/scan"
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

// readInfoPlist usa decoder sequencial sobre o XML convertido.
// readInfoPlist converte para XML (via plutil; nunca parsear saída de
// `plutil -p`, que é instável) e extrai bundle ID e executable.
// Decoder sequencial: chave atual captura o PRÓXIMO <string>, sem
// depender de alinhamento de índices entre listas paralelas.
func readInfoPlist(appPath string) (bundleID, executable string, err error) {
	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	if _, statErr := os.Stat(plistPath); statErr != nil {
		return "", "", fmt.Errorf("sem Info.plist: %w", statErr)
	}
	out, err := exec.Command("plutil", "-convert", "xml1", "-o", "-", plistPath).Output()
	if err != nil {
		return "", "", fmt.Errorf("plutil: %w", err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(out)))
	var currentKey string
	for {
		tok, terr := dec.Token()
		if terr != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "key" {
				var k string
				if dec.DecodeElement(&k, &t) == nil {
					currentKey = k
				}
			} else if t.Name.Local == "string" && currentKey != "" {
				var s string
				if dec.DecodeElement(&s, &t) == nil {
					switch currentKey {
					case "CFBundleIdentifier":
						bundleID = s
					case "CFBundleExecutable":
						executable = s
					}
				}
				currentKey = ""
			}
		}
	}
	if bundleID == "" {
		return "", "", fmt.Errorf("Info.plist sem CFBundleIdentifier")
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
	running := runningSet()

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
			entry := scan.Dir(c.path)
			slots[i] = slot{c.rootIdx, App{
				Name:       strings.TrimSuffix(filepath.Base(c.path), ".app"),
				BundleID:   bundleID,
				Executable: executable,
				Path:       c.path,
				Size:       entry.Size,
				Running:    running[executable],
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

// runningSet lê a lista de processos UMA vez e indexa por nome do
// executável (basename do comm). Match por igualdade exata de string —
// nunca regex (o bundle controla CFBundleExecutable).
func runningSet() map[string]bool {
	set := map[string]bool{}
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err != nil {
		return set
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		set[filepath.Base(line)] = true
	}
	return set
}

// isRunning mantido para compatibilidade; prefira runningSet.
func isRunning(executable string) bool {
	if executable == "" {
		return false
	}
	out, err := exec.Command("pgrep", "-x", "--", executable).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// leftoverCandidates define onde procurar e com qual evidência.
// Sempre nome/ID EXATO; nada de prefixo de vendor.
type candidate struct {
	dir      string
	suffix   string // sufixo do nome do arquivo/diretório
	kind     LeftoverKind
	byBundle bool // true = casa com bundle ID; senão casa com nome do app
}

func candidatesFor(app App) []Leftover {
	home := expand("~")
	name := app.Name
	id := app.BundleID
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
		p := filepath.Join(home, c.dir, c.suffix)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		ev := "app-name"
		if c.byBundle {
			ev = "bundle-id"
		}
		out = append(out, Leftover{
			Path:     p,
			Kind:     c.kind,
			Size:     scan.Dir(p).Size,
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
	for _, a := range ListApps() {
		if a.BundleID == bundleID {
			return planForApp(a, withData), nil
		}
	}
	return nil, fmt.Errorf("%w: bundle ID %q não está em %s", ErrAppNotFound, bundleID, strings.Join(AppsRoots, ", "))
}

// planForApp monta o plano a partir de um App já listado (sem re-escanear).
func planForApp(a App, withData bool) *Plan {
	p := &Plan{App: a, BundleBytes: a.Size, WithData: withData}
	if a.Running {
		p.Refusal = "app está em execução — feche-o antes de desinstalar"
	}
	if !strings.HasSuffix(a.Path, ".app") || !underAppsRoot(a.Path) {
		p.Refusal = "bundle fora das raízes de apps conhecidas"
	}
	p.Leftovers = candidatesFor(a)
	return p
}

func underAppsRoot(path string) bool {
	for _, root := range AppsRoots {
		r := expand(root)
		if path == r || strings.HasPrefix(path, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Execute move o bundle e (se WithData) os leftovers para a Lixeira.
// Tudo reversível; toda ação logada.
func Execute(p *Plan, dryRun bool, log *core.OpLog) (int64, error) {
	if p.Refusal != "" {
		if log != nil {
			log.Append(core.OpRecord{Mode: core.ModeSkipped, Action: "kept", Path: p.App.Path, Reason: "refused: " + p.Refusal})
		}
		return 0, fmt.Errorf("uninstall recusado: %s", p.Refusal)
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
