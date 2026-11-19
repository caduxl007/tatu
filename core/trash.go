package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// homeDir respeita $HOME (os.UserHomeDir), o que permite testes herméticos.
func homeDir() (string, error) {
	return os.UserHomeDir()
}

// TrashPath retorna o caminho da Lixeira do usuário ($HOME/.Trash).
func TrashPath() (string, error) {
	return TrashPathIn("")
}

// TrashPathIn é TrashPath com home injetado ("" = $HOME).
func TrashPathIn(homeOpt string) (string, error) {
	return filepath.Join(homeOrEnv(homeOpt), ".Trash"), nil
}

// MoveToTrash move path para a Lixeira com nome único em colisão.
// Aceita ~ e resolve symlinks. Retorna o destino final na Lixeira.
func MoveToTrash(path string) (string, error) {
	return MoveToTrashIn("", path)
}

// MoveToTrashIn é MoveToTrash com home injetado ("" = $HOME) — a
// Lixeira é sempre a do home informado, nunca a do processo.
func MoveToTrashIn(homeOpt, path string) (string, error) {
	trash, err := TrashPathIn(homeOpt)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", err
	}
	abs := expandIn(homeOpt, path)
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	base := filepath.Base(abs)
	for i := 0; i < maxTrashNameTries; i++ {
		dst := filepath.Join(trash, trashName(base, i))
		var err error
		if info.IsDir() {
			err = renameDirNoClobber(abs, dst)
		} else {
			err = renameFileNoClobber(abs, dst)
		}
		if err == nil {
			return dst, nil
		}
		if !errors.Is(err, errTrashNameTaken) {
			return "", err
		}
	}
	return "", fmt.Errorf("lixeira: sem nome livre para %q após %d tentativas", base, maxTrashNameTries)
}

// maxTrashNameTries limita a busca por nome livre na Lixeira.
const maxTrashNameTries = 1000

var errTrashNameTaken = errors.New("nome ocupado na Lixeira")

// trashName gera o i-ésimo candidato: base, "stem HH-MM-SS.mmm.ext",
// "stem HH-MM-SS.mmm N.ext"… Leftovers com o mesmo basename (Caches/<id>,
// WebKit/<id>…) são movidos no mesmo milissegundo; o timestamp sozinho
// colidia — diretório falhava no meio do lote, arquivo SOBRESCREVIA o
// item anterior já na Lixeira.
func trashName(base string, i int) string {
	if i == 0 {
		return base
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stamp := time.Now().Format("15-04-05.000")
	if i == 1 {
		return fmt.Sprintf("%s %s%s", stem, stamp, ext)
	}
	return fmt.Sprintf("%s %s %d%s", stem, stamp, i, ext)
}

// renameFileNoClobber: rename(2) de arquivo SOBRESCREVE o destino, então
// o nome é reservado atomicamente com um placeholder O_EXCL e o rename só
// substitui esse placeholder vazio, nunca um item já na Lixeira.
func renameFileNoClobber(src, dst string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if os.IsExist(err) {
		return errTrashNameTaken
	}
	if err != nil {
		return err
	}
	f.Close()
	if err := os.Rename(src, dst); err != nil {
		os.Remove(dst) // só o placeholder vazio criado acima
		return err
	}
	return nil
}

// renameDirNoClobber: rename(2) de diretório não sobrescreve conteúdo
// (destino não vazio → ENOTEMPTY/EEXIST, arquivo → ENOTDIR). Falha com o
// destino existente = nome ocupado, tenta o próximo.
func renameDirNoClobber(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if _, lerr := os.Lstat(dst); lerr == nil {
		return errTrashNameTaken
	}
	return err
}
