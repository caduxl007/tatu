package ui

import (
	"bytes"
	"strings"
	"testing"
)

// App names (.app files) and paths are third-party data: ESC/CR printed
// raw repaint the screen or the confirmation prompt.
func TestSafeStripsControlSequences(t *testing.T) {
	in := "Evil\x1b[2J\rApp\x07\u009bX\ttab"
	got := Safe(in)
	for _, bad := range []string{"\x1b", "\r", "\x07", "\u009b"} {
		if strings.Contains(got, bad) {
			t.Errorf("Safe(%q) = %q still contains %q", in, got, bad)
		}
	}
	if !strings.Contains(got, "Evil") || !strings.Contains(got, "App") {
		t.Errorf("Safe destroyed the readable text: %q", got)
	}
}

// Off a TTY (pipe, file) there are no escapes: neither color nor injected.
func TestItemAndSectionArePlainWhenNotATTY(t *testing.T) {
	var buf bytes.Buffer
	Section(&buf, "Section\x1b[2J")
	Item(&buf, "✓", Green, "Evil\x1b[31m", "1 GB", "~/x\x1b]0;title\x07")
	if strings.Contains(buf.String(), "\x1b") {
		t.Fatalf("non-TTY output with an escape: %q", buf.String())
	}
}
