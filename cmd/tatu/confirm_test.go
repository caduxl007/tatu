package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfirmGateSkipsWhenDryRunOrYes(t *testing.T) {
	for _, c := range []struct{ dry, yes bool }{{true, false}, {false, true}, {true, true}} {
		var out bytes.Buffer
		if err := confirmGate(strings.NewReader(""), false, &out, "clean", "delete?", c.dry, c.yes); err != nil {
			t.Fatalf("dry=%v yes=%v: %v", c.dry, c.yes, err)
		}
		if out.Len() != 0 {
			t.Fatalf("expected no prompt, got %q", out.String())
		}
	}
}

func TestConfirmGateRefusesNonTTY(t *testing.T) {
	in := strings.NewReader("SIM\n") // not even a SIM via pipe gets through
	err := confirmGate(in, false, &bytes.Buffer{}, "purge", "delete?", false, false)
	if err == nil || !strings.Contains(err.Error(), "purge: real mode requires --yes") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfirmGateAcceptsOnlyExactSIM(t *testing.T) {
	for _, ok := range []string{"SIM\n", "SIM", "  SIM  \n"} {
		var out bytes.Buffer
		if err := confirmGate(strings.NewReader(ok), true, &out, "clean", "delete 3 GB?", false, false); err != nil {
			t.Errorf("%q should confirm: %v", ok, err)
		}
		if !strings.Contains(out.String(), "delete 3 GB?") || !strings.Contains(out.String(), "[type SIM]") {
			t.Errorf("incomplete prompt: %q", out.String())
		}
	}
	// "SIM junk" used to pass: fmt.Scanln reads only the first word.
	for _, bad := range []string{"", "\n", "sim\n", "Sim\n", "S\n", "SIM junk\n", "SIMSIM\n", "no\n"} {
		err := confirmGate(strings.NewReader(bad), true, &bytes.Buffer{}, "uninstall", "?", false, false)
		if err == nil || !strings.Contains(err.Error(), "uninstall: aborted by user") {
			t.Errorf("%q should abort, err=%v", bad, err)
		}
	}
}
