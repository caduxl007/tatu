package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// purgeArtifactNames são os ÚNICOS nomes de diretório que o funil do
// purge aceita apagar. Vivem no core (não em purge.Artifacts, que é var
// pública de descoberta): um embutidor que acrescente "src" à descoberta
// continua barrado aqui (ADR-016).
var purgeArtifactNames = []string{"node_modules", "target", "dist", "build", ".build", ".next", ".turbo", "vendor"}

// PurgeArtifactNames devolve uma cópia dos nomes aceitos pelo funil.
func PurgeArtifactNames() []string {
	return append([]string(nil), purgeArtifactNames...)
}

// IsPurgeArtifactName informa se name é um artifact que o funil aceita.
func IsPurgeArtifactName(name string) bool {
	for _, a := range purgeArtifactNames {
		if name == a {
			return true
		}
	}
	return false
}

// PurgeRemove apaga permanentemente um artifact rebuildável de projeto
// (node_modules, target…). Fora das AllowedCleanRoots POR DESIGN (ADR-011):
// purge é uma superfície separada, guardada por idade, proteções (.git
// aninhado, chaves de deploy) e --yes explícito — não por allowlist de
// caches. Mas o funil decide sozinho o que NUNCA é artifact (ADR-016).
// Como toda deleção, passa por core e deixa oplog.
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

// validatePurgePath: caminho absoluto e canônico, nome de artifact,
// diretório REAL (symlink com nome de artifact não é seguido nem apagado)
// e fora das áreas que nunca contêm artifact de projeto.
func validatePurgePath(path string) error {
	if !filepath.IsAbs(path) || path != filepath.Clean(path) {
		return fmt.Errorf("purge: %q não é caminho absoluto canônico", path)
	}
	if !IsPurgeArtifactName(filepath.Base(path)) {
		return fmt.Errorf("purge: %q não é artifact rebuildável (%s)", path, strings.Join(purgeArtifactNames, ", "))
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("purge: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("purge: %q não é diretório real (symlink não é seguido)", path)
	}
	// Onde o artifact REALMENTE está: pai com symlinks resolvidos.
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("purge: %w", err)
	}
	return checkPurgeArea(filepath.Join(parent, filepath.Base(path)))
}

// ValidatePurgeRoot recusa raízes de purge amplas demais: o walk desce
// até 6 níveis e achar build/dist/vendor em ~/Library ou ~/Documents é
// apagar dado de app/usuário PERMANENTEMENTE. Aceita ~.
func ValidatePurgeRoot(root string) error {
	abs := expandIn("", root)
	if root == "" || !filepath.IsAbs(abs) {
		return fmt.Errorf("raiz %q: use caminho absoluto ou com ~", root)
	}
	return checkPurgeArea(resolve(filepath.Clean(abs)))
}

// checkPurgeArea (caminho já resolvido): nunca "/", prefixo protegido,
// o próprio home ou um ancestral dele, nem nada sob ~/Library.
// Sem HOME determinável → recusa (fail-closed).
func checkPurgeArea(resolved string) error {
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(resolved, p) {
			return fmt.Errorf("%q está sob raiz protegida %s", resolved, p)
		}
	}
	home := resolve("~")
	if home == "" || home == string(filepath.Separator) || !filepath.IsAbs(home) {
		return fmt.Errorf("HOME indeterminado: purge recusado")
	}
	if within(home, resolved) {
		return fmt.Errorf("%q é o home ou um ancestral dele", resolved)
	}
	if within(resolved, filepath.Join(home, "Library")) {
		return fmt.Errorf("%q está sob ~/Library (dados de apps, nunca projeto)", resolved)
	}
	return nil
}

// within: p é dir ou está sob dir.
func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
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

// TrashCleanPathIn move um filho de target de limpeza para a Lixeira
// DEPOIS de revalidar contra a allowlist — o par de RemoveCleanPathIn
// para targets com Trash: true.
func TrashCleanPathIn(homeOpt, path string) (string, error) {
	if err := ValidateCleanPathIn(homeOpt, path); err != nil {
		return "", err
	}
	return MoveToTrashIn(homeOpt, path)
}

// RemoveCleanPath é RemoveCleanPathIn contra o $HOME do processo.
func RemoveCleanPath(path string) error {
	return RemoveCleanPathIn("", path)
}
