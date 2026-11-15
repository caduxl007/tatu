package core

import (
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

// TrashPath retorna o caminho da Lixeira do usuário.
func TrashPath() (string, error) {
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".Trash"), nil
}

// MoveToTrash move path para a Lixeira com nome único em colisão.
// Aceita ~ e resolve symlinks. Retorna o destino final na Lixeira.
func MoveToTrash(path string) (string, error) {
	trash, err := TrashPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", err
	}
	abs := expand(path)
	base := filepath.Base(abs)
	dst := filepath.Join(trash, base)
	if _, err := os.Stat(dst); err == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		dst = filepath.Join(trash, fmt.Sprintf("%s %s%s", stem, time.Now().Format("15-04-05.000"), ext))
	}
	if err := os.Rename(abs, dst); err != nil {
		return "", err
	}
	return dst, nil
}
