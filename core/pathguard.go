package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProtectedPrefixes são raízes que a lib nunca toca, nem com sudo.
// Espelham as áreas protegidas por SIP do macOS.
var ProtectedPrefixes = []string{
	"/System",
	"/Library/Apple",
	"/private/var/db/powerlog", // DBs vivos de telemetria
	"/Library/Updates",         // staging do Software Update
	"/macOS Install Data",
}

// AllowedCleanRoots são as únicas raízes sob as quais alvos de limpeza
// podem residir. Um alvo fora delas é recusado (fail-closed).
// ~/Library/pnpm e ~/Library/Developer/Xcode entraram por ADR-009
// (store do pnpm e build artifacts do Xcode são rebuildáveis; Archives
// e dados de usuário sob a mesma raiz nunca viram target).
var AllowedCleanRoots = []string{
	"~/Library/Caches",
	"~/Library/Logs",
	"~/Library/Application Support",
	"~/Library/Containers",
	"~/Library/Group Containers",
	"~/Library/WebKit",
	"~/Library/Saved Application State",
	"~/Library/pnpm",
	"~/Library/Developer/Xcode",
}

var ErrProtectedPath = errors.New("path is protected or outside allowed roots")

// ErrUnsafeHome: HOME ausente, relativo, "/" ou inexistente. Toda raiz
// permitida é relativa ao home — com HOME="/" a allowlist virava
// /Library/* do sistema. Fail-closed.
var ErrUnsafeHome = errors.New("unsafe or missing HOME")

// SafeHome devolve o home efetivo (injetado ou $HOME) se for um diretório
// absoluto existente e não for a raiz; senão ErrUnsafeHome.
func SafeHome(homeOpt string) (string, error) {
	home := homeOrEnv(homeOpt)
	if home == "" || !filepath.IsAbs(home) {
		return "", fmt.Errorf("%w: %q não é caminho absoluto", ErrUnsafeHome, home)
	}
	home = filepath.Clean(home)
	if home == string(filepath.Separator) {
		return "", fmt.Errorf("%w: home é a raiz do disco", ErrUnsafeHome)
	}
	fi, err := os.Stat(home)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%w: %q não é um diretório existente", ErrUnsafeHome, home)
	}
	if r, err := filepath.EvalSymlinks(home); err != nil || r == string(filepath.Separator) {
		return "", fmt.Errorf("%w: %q resolve para a raiz ou não resolve", ErrUnsafeHome, home)
	}
	return home, nil
}

func expand(p string) string {
	return expandIn("", p)
}

// expandIn resolve ~ contra home injetado ("" = $HOME do processo).
func expandIn(homeOpt, p string) string {
	if strings.HasPrefix(p, "~") {
		return filepath.Join(homeOrEnv(homeOpt), strings.TrimPrefix(p, "~"))
	}
	return p
}

// homeOrEnv devolve o home injetado ou o do ambiente.
func homeOrEnv(homeOpt string) string {
	if homeOpt != "" {
		return homeOpt
	}
	home, _ := homeDir()
	return home
}

// resolve aplica EvalSymlinks + Abs; para caminhos inexistentes, resolve
// o ancestral existente mais próximo e reapensa o resto — sem isso, um
// target ainda não criado sob /var fica fora do prefixo /private/var.
func resolve(p string) string {
	return resolveIn("", p)
}

func resolveIn(homeOpt, p string) string {
	abs := expandIn(homeOpt, p)
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	} else {
		// Sobe até o ancestral existente mais próximo, resolve e reapensa.
		var suffix []string
		dir, base := filepath.Split(abs)
		if base != "" {
			suffix = append(suffix, base)
		}
		d := filepath.Clean(dir)
		for {
			if r2, err2 := filepath.EvalSymlinks(d); err2 == nil {
				for i := len(suffix) - 1; i >= 0; i-- {
					r2 = filepath.Join(r2, suffix[i])
				}
				abs = r2
				break
			}
			if d == string(filepath.Separator) || d == "." {
				break
			}
			parent, name := filepath.Split(d)
			if name == "" {
				break
			}
			suffix = append(suffix, name)
			d = filepath.Clean(parent)
		}
	}
	if a, err := filepath.Abs(abs); err == nil {
		abs = a
	}
	return abs
}

// rootIsReal: nenhum componente entre o home e a raiz permitida é symlink
// (Lstat em cada nível: Library, Library/Logs…).
func rootIsReal(homeOpt, root string) bool {
	home := filepath.Clean(homeOrEnv(homeOpt))
	rel, err := filepath.Rel(home, filepath.Clean(expandIn(homeOpt, root)))
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	cur := home
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return true // ainda não existe: nada a alargar
		}
		if err != nil {
			return false
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// ValidateCleanPath valida que path é um alvo de limpeza legítimo
// (contra o $HOME do processo). Embutidores usam ValidateCleanPathIn.
func ValidateCleanPath(path string) error {
	return ValidateCleanPathIn("", path)
}

// ValidateCleanPathIn é ValidateCleanPath com home injetado ("" = $HOME).
func ValidateCleanPathIn(homeOpt, path string) error {
	if _, err := SafeHome(homeOpt); err != nil {
		return fmt.Errorf("%w (%v)", ErrProtectedPath, err)
	}
	resolved := resolveIn(homeOpt, path)
	if resolved == "" {
		return ErrProtectedPath
	}
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(resolved, p) {
			return ErrProtectedPath
		}
	}
	// home também em espaço resolvido (symlinks): /var vs /private/var
	home := resolveIn(homeOpt, "~")
	for _, root := range AllowedCleanRoots {
		r := resolveIn(homeOpt, root)
		if resolved == r || strings.HasPrefix(resolved, r+string(filepath.Separator)) {
			// raiz (ou ~/Library no caminho) que é symlink alarga a allowlist:
			// ~/Library/Logs -> ~ faria user-logs limpar o home inteiro
			if !rootIsReal(homeOpt, root) {
				return fmt.Errorf("%w: raiz %s é (ou passa por) um symlink", ErrProtectedPath, root)
			}
			if resolved != home && !strings.HasPrefix(resolved, home+string(filepath.Separator)) {
				return ErrProtectedPath
			}
			return nil
		}
	}
	return ErrProtectedPath
}

// PathWithin informa se p é dir ou está sob dir (caminhos já resolvidos).
// O APFS não diferencia maiúsculas: `~/library` É `~/Library`. Compara sem
// caixa (lado conservador: em volume case-sensitive no máximo protege a
// mais) e, para o que existe no disco, também por identidade de arquivo
// (os.SameFile) — cobre normalização Unicode e grafias que a string não
// pega. Base de toda checagem de área/sobreposição que PROTEGE algo.
func PathWithin(p, dir string) bool {
	if withinFold(p, dir) {
		return true
	}
	di, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for q := p; ; {
		if qi, err := os.Stat(q); err == nil && os.SameFile(qi, di) {
			return true
		}
		parent := filepath.Dir(q)
		if parent == q {
			return false
		}
		q = parent
	}
}

func withinFold(p, dir string) bool {
	dir = strings.TrimSuffix(dir, string(filepath.Separator))
	if len(p) < len(dir) || !strings.EqualFold(p[:len(dir)], dir) {
		return false
	}
	return len(p) == len(dir) || p[len(dir)] == filepath.Separator
}
