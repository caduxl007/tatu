package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrPartialRemoval: a remoção começou e parou no meio (parte já apagada).
// O oplog recebe um registro "partial" — nunca "mantido".
var ErrPartialRemoval = errors.New("partial removal")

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
		if _, statErr := os.Lstat(path); statErr == nil {
			// apagou uma parte e parou: registra a verdade (regra 9)
			if log != nil {
				log.Append(OpRecord{Mode: ModePermanent, Action: "partial", Path: path,
					Reason: "purge:artifact incompleto: " + err.Error()})
			}
			return fmt.Errorf("%w: %s: %v", ErrPartialRemoval, path, err)
		}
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
	resolved := resolve(filepath.Clean(abs))
	if err := checkPurgeArea(resolved); err != nil {
		return err
	}
	// As pastas-padrão do macOS EM SI guardam dado autoral (um "build" ou
	// "dist" em ~/Documents é trabalho do usuário). Subpasta delas, como
	// ~/Documents/code, é escolha explícita e vale.
	home := resolve("~")
	for _, std := range userFolders {
		p := filepath.Join(home, std)
		if PathWithin(resolved, p) && PathWithin(p, resolved) {
			return fmt.Errorf("raiz %q é a pasta ~/%s inteira — use a subpasta dos projetos (ex.: ~/%s/code)", root, std, std)
		}
	}
	return nil
}

// userFolders: pastas-padrão do usuário que nunca são raiz de purge inteiras.
var userFolders = []string{"Documents", "Desktop", "Downloads", "Pictures", "Movies", "Music", "Public", "Applications"}

// checkPurgeArea (caminho já resolvido): nunca "/", prefixo protegido,
// o próprio home ou um ancestral dele, nem nada sob ~/Library.
// Sem HOME determinável → recusa (fail-closed).
func checkPurgeArea(resolved string) error {
	for _, p := range ProtectedPrefixes {
		if strings.HasPrefix(strings.ToLower(resolved), strings.ToLower(p)) {
			return fmt.Errorf("%q está sob raiz protegida %s", resolved, p)
		}
	}
	if _, err := SafeHome(""); err != nil {
		return fmt.Errorf("purge recusado: %w", err)
	}
	home := resolve("~")
	if PathWithin(home, resolved) {
		return fmt.Errorf("%q é o home ou um ancestral dele", resolved)
	}
	if PathWithin(resolved, filepath.Join(home, "Library")) {
		return fmt.Errorf("%q está sob ~/Library (dados de apps, nunca projeto)", resolved)
	}
	// Allowlist (ADR-025): projetos vivem no home ou num volume externo
	// (/Volumes/<volume>/<pasta>). /Applications, /opt/homebrew, /usr/local,
	// /Users/Shared… nunca.
	underVolume := false
	if rest, ok := strings.CutPrefix(strings.ToLower(resolved), "/volumes/"); ok {
		underVolume = strings.Contains(strings.Trim(rest, "/"), "/")
	}
	if !PathWithin(resolved, home) && !underVolume {
		return fmt.Errorf("%q está fora do home e de volumes externos (/Volumes/<volume>/<pasta>)", resolved)
	}
	// Dentro de um bundle .app é código de app (node_modules de Electron).
	for _, part := range strings.Split(resolved, string(filepath.Separator)) {
		if strings.HasSuffix(strings.ToLower(part), ".app") {
			return fmt.Errorf("%q está dentro de um app (%s)", resolved, part)
		}
	}
	return nil
}

// RemoveCleanPath apaga um filho de target de limpeza DEPOIS de
// revalidar contra a allowlist. É o único caminho por onde a limpeza
// de conteúdo de cache pode chamar RemoveAll — o funil (ADR-014).
func RemoveCleanPathIn(homeOpt, path string) error {
	abs, err := funnelPath(homeOpt, path)
	if err != nil {
		return err
	}
	return os.RemoveAll(abs) // exatamente o que foi validado
}

// funnelPath expande ~, exige caminho absoluto e valida — o funil age
// sobre ESSA string (validar a expandida e apagar a crua apagava
// ./~/Library/... relativo ao cwd).
func funnelPath(homeOpt, path string) (string, error) {
	abs := filepath.Clean(expandIn(homeOpt, path))
	if !filepath.IsAbs(abs) {
		return "", fmt.Errorf("%w: %q não é caminho absoluto", ErrProtectedPath, path)
	}
	if err := ValidateCleanPathIn(homeOpt, abs); err != nil {
		return "", err
	}
	if err := refuseOwnLog(homeOpt, abs); err != nil {
		return "", err
	}
	return abs, nil
}

// TrashCleanPathIn move um filho de target de limpeza para a Lixeira
// DEPOIS de revalidar contra a allowlist — o par de RemoveCleanPathIn
// para targets com Trash: true.
func TrashCleanPathIn(homeOpt, path string) (string, error) {
	abs, err := funnelPath(homeOpt, path)
	if err != nil {
		return "", err
	}
	return MoveToTrashIn(homeOpt, abs)
}

// refuseOwnLog: o funil nunca apaga o diretório do operations.log nem um
// ancestral dele — apagar a auditoria é o oposto do que ela existe para
// garantir (ADR-027).
func refuseOwnLog(homeOpt, path string) error {
	resolved := resolveIn(homeOpt, path)
	logDir := resolveIn(homeOpt, OpLogDir(homeOpt))
	if PathWithin(resolved, logDir) || PathWithin(logDir, resolved) {
		return fmt.Errorf("%w: %s contém o operations.log do tatu", ErrProtectedPath, path)
	}
	return nil
}

// RemoveCleanPath é RemoveCleanPathIn contra o $HOME do processo.
func RemoveCleanPath(path string) error {
	return RemoveCleanPathIn("", path)
}
