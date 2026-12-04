package uninstall

import (
	"os"
	"testing"
)

// Tests are hermetic: never query the real machine's Spotlight.
// Tests that need the Spotlight inventory override it themselves.
func TestMain(m *testing.M) {
	SpotlightBundleIDs = func() []string { return nil }
	os.Exit(m.Run())
}
