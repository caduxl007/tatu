package clean

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/caduxl007/tatu/core"
)

// Whitelist é a lista de caminhos protegidos pelo usuário
// (~/.config/tatu/whitelist, um caminho por linha, # inicia comentário).
//
// Contrato fail-closed: arquivo ausente = lista vazia; arquivo existente
// mas ilegível = ERRO, e a limpeza para. Nunca segue sem a whitelist.
type Whitelist struct {
	// home contra o qual entradas com ~ resolvem (injeção p/ lib;
	// vazio = $HOME do processo).
	home string
	// Entries são os caminhos protegidos, como escritos no arquivo.
	Entries []string `json:"entries"`
}

// vazio-útil p/ chamadores: Matches em lista vazia sempre é false.
var _ = Whitelist{}.Matches

// WhitelistPath retorna o caminho do arquivo de whitelist.
func WhitelistPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".config/tatu/whitelist"
	}
	return filepath.Join(home, ".config", "tatu", "whitelist")
}

// LoadWhitelist carrega a whitelist do disco (caminho default do usuário).
//   - arquivo não existe: retorna lista vazia, sem erro
//   - arquivo existe mas ilegível ou com linha inválida: erro (fail-closed),
//     sempre wrap da sentinela ErrWhitelistUnreadable
func LoadWhitelist() (Whitelist, error) {
	return loadWhitelistAt(WhitelistPath(), "")
}

// loadWhitelistAt é LoadWhitelist com caminho e home injetados (lib).
func loadWhitelistAt(path, home string) (Whitelist, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// Ausente de verdade = lista vazia. Mas um symlink quebrado (dotfiles
		// cujo alvo mudou, arquivo do iCloud não baixado) EXISTE: o usuário
		// tem uma whitelist que não conseguimos ler — fail-closed.
		if _, lerr := os.Lstat(path); lerr == nil {
			return Whitelist{home: home}, fmt.Errorf("%w: %s existe mas aponta para algo que não existe: limpeza abortada por fail-closed", ErrWhitelistUnreadable, path)
		}
		return Whitelist{home: home}, nil
	}
	if err != nil {
		return Whitelist{home: home}, fmt.Errorf("%w: %s existe mas não pôde ser lida (%v): limpeza abortada por fail-closed", ErrWhitelistUnreadable, path, err)
	}
	wl := Whitelist{home: home}
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "\t") {
			return Whitelist{home: home}, fmt.Errorf("%w: linha %d: tab não é separador — um caminho por linha (%q)", ErrWhitelistUnreadable, i+1, line)
		}
		if !filepath.IsAbs(line) && !strings.HasPrefix(line, "~") {
			return Whitelist{home: home}, fmt.Errorf("%w: linha %d: use caminho absoluto ou com ~ (%q)", ErrWhitelistUnreadable, i+1, line)
		}
		wl.Entries = append(wl.Entries, line)
	}
	return wl, nil
}

// Matches informa se path conflita com qualquer entrada da whitelist.
// Conflito = sobreposição em espaço resolvido (symlinks resolvidos):
// o target está sob a entrada, ou a entrada está sob o target.
// Em caso de dúvida, protege — nunca o contrário.
func (wl Whitelist) Matches(path string) bool {
	if len(wl.Entries) == 0 {
		return false
	}
	home := wl.home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	abs := resolvePathIn(home, path)
	for _, entry := range wl.Entries {
		e := resolvePathIn(home, entry)
		// sobreposição nos dois sentidos, sem caixa e por identidade de
		// arquivo: `~/Library/Caches/yarn` protege a pasta real `Yarn`
		if core.PathWithin(abs, e) || core.PathWithin(e, abs) {
			return true
		}
	}
	return false
}

func resolvePath(p string) string { return resolvePathIn("", p) }

func resolvePathIn(home, p string) string {
	if strings.HasPrefix(p, "~") {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	// ancestral existente mais próximo
	dir, base := filepath.Split(abs)
	if r, err := filepath.EvalSymlinks(filepath.Clean(dir)); err == nil {
		return filepath.Join(r, base)
	}
	return abs
}
