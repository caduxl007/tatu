package ui

import (
	"bytes"
	"strings"
	"testing"
)

// Nome de app (arquivo .app) e caminhos são dados de terceiros: ESC/CR
// impressos crus repintam a tela ou o prompt de confirmação.
func TestSafeStripsControlSequences(t *testing.T) {
	in := "Evil\x1b[2J\rApp\x07\u009bX\ttab"
	got := Safe(in)
	for _, bad := range []string{"\x1b", "\r", "\x07", "\u009b"} {
		if strings.Contains(got, bad) {
			t.Errorf("Safe(%q) = %q ainda contém %q", in, got, bad)
		}
	}
	if !strings.Contains(got, "Evil") || !strings.Contains(got, "App") {
		t.Errorf("Safe destruiu o texto legível: %q", got)
	}
}

// Fora de TTY (pipe, arquivo) não há escapes: nem de cor, nem injetados.
func TestItemAndSectionArePlainWhenNotATTY(t *testing.T) {
	var buf bytes.Buffer
	Section(&buf, "Seção\x1b[2J")
	Item(&buf, "✓", Green, "Evil\x1b[31m", "1 GB", "~/x\x1b]0;title\x07")
	if strings.Contains(buf.String(), "\x1b") {
		t.Fatalf("saída fora de TTY com escape: %q", buf.String())
	}
}
