package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caduxl007/tatu/purge"
)

// Raiz insegura (ADR-016) não é "roots ilegíveis": a mensagem precisa
// nomear a causa certa para o usuário saber o que corrigir.
func TestPurgeUnsafeRootMessage(t *testing.T) {
	home := hermeticCLI(t)
	cfg := filepath.Join(home, ".config", "tatu", "purge_roots")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("~\n"), 0o644)

	errFile, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stderr
	os.Stderr = errFile
	runErr := cmdPurge(nil)
	os.Stderr = orig
	errFile.Close()

	if !errors.Is(runErr, purge.ErrUnsafeRoot) {
		t.Fatalf("err = %v, want ErrUnsafeRoot", runErr)
	}
	out, _ := os.ReadFile(errFile.Name())
	if strings.Contains(string(out), "ilegíveis") || !strings.Contains(string(out), "insegura") {
		t.Fatalf("mensagem deveria nomear raiz insegura, got %q", out)
	}
}
