package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PurgeRemove apaga permanentemente um artifact rebuildável de projeto
// (node_modules, target…). Fora das AllowedCleanRoots POR DESIGN (ADR-011):
// purge é uma superfície separada, guardada por idade, proteções (.git
// aninhado, chaves de deploy) e --yes explícito — não por allowlist de
// caches. Como toda deleção, passa por core e deixa oplog.
func PurgeRemove(path string, size int64, log *OpLog) error {
	if err := validatePurgePath(path); err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	if log != nil {
		log.Append(OpRecord{
			Mode:   ModePermanent,
			Action: "removed",
			Path:   path,
			Bytes:  size,
			Reason: "purge:artifact",
		})
	}
	return nil
}

// validatePurgePath fecha o funil do purge contra entradas absurdas:
// vazio, raiz, e qualquer prefixo protegido (SIP) são recusados.
func validatePurgePath(path string) error {
	if path == "" || path == "." || path == "/" || path == string(filepath.Separator) {
		return fmt.Errorf("purge: caminho inválido %q", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		resolved = path
	}
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(resolved, p) {
			return fmt.Errorf("purge: %q está sob raiz protegida %s", path, p)
		}
	}
	return nil
}

// RemoveCleanPath apaga um filho de target de limpeza DEPOIS de
// revalidar contra a allowlist. É o único caminho por onde a limpeza
// de conteúdo de cache pode chamar RemoveAll — o funil (ADR-014).
func RemoveCleanPathIn(homeOpt, path string) error {
	if err := ValidateCleanPathIn(homeOpt, path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// RemoveCleanPath é RemoveCleanPathIn contra o $HOME do processo.
func RemoveCleanPath(path string) error {
	return RemoveCleanPathIn("", path)
}
