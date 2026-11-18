package core

import (
	"errors"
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

// ValidateCleanPath valida que path é um alvo de limpeza legítimo
// (contra o $HOME do processo). Embutidores usam ValidateCleanPathIn.
func ValidateCleanPath(path string) error {
	return ValidateCleanPathIn("", path)
}

// ValidateCleanPathIn é ValidateCleanPath com home injetado ("" = $HOME).
func ValidateCleanPathIn(homeOpt, path string) error {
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
			if !strings.HasPrefix(resolved, home) {
				return ErrProtectedPath
			}
			return nil
		}
	}
	return ErrProtectedPath
}
