package status

import "testing"

func TestParseVMStat(t *testing.T) {
	out := `pages free:                          100000.
Pages active:                          200000.
Pages inactive:                        300000.
Pages speculative:                     5000.
Pages wired down:                      100000.`
	got := parseVMStat(out)
	// 200000+300000+5000+100000 = 605000
	if got != 605000 {
		t.Fatalf("parseVMStat = %d, want 605000", got)
	}
}

func TestParseVMStatEmpty(t *testing.T) {
	if got := parseVMStat("nonsense"); got != 0 {
		t.Fatalf("parseVMStat = %d, want 0", got)
	}
}

func TestSysctlError(t *testing.T) {
	if _, err := sysctlUint64("hw.doesnotexist"); err == nil {
		t.Fatal("expected error for unknown sysctl")
	}
}
