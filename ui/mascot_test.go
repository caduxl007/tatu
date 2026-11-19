package ui

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func stripANSI(s string) string {
	var out strings.Builder
	inEsc := false
	for i := 0; i < len(s); i++ {
		if s[i] == '\033' {
			inEsc = true
			continue
		}
		if inEsc {
			if (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z') {
				inEsc = false
			}
			continue
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// Grade precisa manter largura uniforme de 24 colunas e 9 linhas de half-block.
func TestMascotLinesGeometry(t *testing.T) {
	lines := MascotLines()
	if len(lines) != 9 {
		t.Fatalf("len(MascotLines) = %d, want 9", len(lines))
	}
	for i, l := range lines {
		plain := stripANSI(l)
		cols := utf8.RuneCountInString(plain)
		if cols != 24 {
			t.Fatalf("line %d visual width = %d, want 24 (%q)", i, cols, plain)
		}
	}
	if !strings.Contains(Mascot(), "\033[38;2;") {
		t.Fatal("expected TrueColor ANSI sequences in Mascot()")
	}
}

// Em pipe/buffer não-TTY, Banner nunca vaza escapes ANSI (regra de pipes limpos).
func TestBannerNonTTYIsPlainText(t *testing.T) {
	var buf bytes.Buffer
	Banner(&buf, "v0.2.0")
	got := buf.String()
	if strings.Contains(got, "\033[") {
		t.Fatalf("unexpected ANSI escape in non-TTY Banner: %q", got)
	}
	want := "tatu v0.2.0 — limpeza segura para macOS\n"
	if got != want {
		t.Fatalf("Banner non-TTY = %q, want %q", got, want)
	}
}
