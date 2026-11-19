package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfirmGateSkipsWhenDryRunOrYes(t *testing.T) {
	for _, c := range []struct{ dry, yes bool }{{true, false}, {false, true}, {true, true}} {
		var out bytes.Buffer
		if err := confirmGate(strings.NewReader(""), false, &out, "clean", "apagar?", c.dry, c.yes); err != nil {
			t.Fatalf("dry=%v yes=%v: %v", c.dry, c.yes, err)
		}
		if out.Len() != 0 {
			t.Fatalf("sem prompt esperado, got %q", out.String())
		}
	}
}

func TestConfirmGateRefusesNonTTY(t *testing.T) {
	in := strings.NewReader("SIM\n") // nem um SIM via pipe passa
	err := confirmGate(in, false, &bytes.Buffer{}, "purge", "apagar?", false, false)
	if err == nil || !strings.Contains(err.Error(), "purge: modo real exige --yes") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfirmGateAcceptsOnlyExactSIM(t *testing.T) {
	for _, ok := range []string{"SIM\n", "SIM", "  SIM  \n"} {
		var out bytes.Buffer
		if err := confirmGate(strings.NewReader(ok), true, &out, "clean", "apagar 3 GB?", false, false); err != nil {
			t.Errorf("%q deveria confirmar: %v", ok, err)
		}
		if !strings.Contains(out.String(), "apagar 3 GB?") || !strings.Contains(out.String(), "[digite SIM]") {
			t.Errorf("prompt incompleto: %q", out.String())
		}
	}
	// "SIM lixo" passava: fmt.Scanln lê só a primeira palavra.
	for _, bad := range []string{"", "\n", "sim\n", "Sim\n", "S\n", "SIM lixo\n", "SIMSIM\n", "não\n"} {
		err := confirmGate(strings.NewReader(bad), true, &bytes.Buffer{}, "uninstall", "?", false, false)
		if err == nil || !strings.Contains(err.Error(), "uninstall: abortado pelo usuário") {
			t.Errorf("%q deveria abortar, err=%v", bad, err)
		}
	}
}
