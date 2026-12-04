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
	in := strings.NewReader("YES\n") // not even a YES via pipe gets through
	err := confirmGate(in, false, &bytes.Buffer{}, "purge", "delete?", false, false)
	if err == nil || !strings.Contains(err.Error(), "purge: real mode requires --yes") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfirmGateAcceptsOnlyExactYES(t *testing.T) {
	for _, ok := range []string{"YES\n", "YES", "  YES  \n"} {
		var out bytes.Buffer
		if err := confirmGate(strings.NewReader(ok), true, &out, "clean", "delete 3 GB?", false, false); err != nil {
			t.Errorf("%q should confirm: %v", ok, err)
		}
		if !strings.Contains(out.String(), "delete 3 GB?") || !strings.Contains(out.String(), "[type YES]") {
			t.Errorf("incomplete prompt: %q", out.String())
		}
	}
	// "YES junk" used to pass: fmt.Scanln reads only the first word.
	for _, bad := range []string{"", "\n", "yes\n", "Yes\n", "Y\n", "SIM\n", "YES junk\n", "YESYES\n", "no\n"} {
		err := confirmGate(strings.NewReader(bad), true, &bytes.Buffer{}, "uninstall", "?", false, false)
		if err == nil || !strings.Contains(err.Error(), "uninstall: aborted by user") {
			t.Errorf("%q should abort, err=%v", bad, err)
		}
	}
}
