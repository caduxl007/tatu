package uninstall

import (
	"os"
	"testing"
)

// Testes são herméticos: nada de consultar o Spotlight da máquina real.
// Quem precisa do inventário do Spotlight sobrescreve no próprio teste.
func TestMain(m *testing.M) {
	SpotlightBundleIDs = func() []string { return nil }
	os.Exit(m.Run())
}
