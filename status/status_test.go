package status

import (
	"context"
	"testing"
)

func TestParseVMStat(t *testing.T) {
	out := `pages free:                          100000.
Pages active:                          200000.
Pages inactive:                        300000.
Pages speculative:                     5000.
Pages wired down:                      100000.`
	got, pageSize := parseVMStat(out)
	// 200000+300000+5000+100000 = 605000
	if got != 605000 {
		t.Fatalf("parseVMStat pages = %d, want 605000", got)
	}
	if pageSize != 0 {
		t.Fatalf("without a page size header, pageSize = %d, want 0", pageSize)
	}
}

func TestParseVMStatEmpty(t *testing.T) {
	got, pageSize := parseVMStat("nonsense")
	if got != 0 || pageSize != 0 {
		t.Fatalf("parseVMStat = %d/%d, want 0/0", got, pageSize)
	}
}

// The header carries the REAL page size (4KB on Intel, 16KB on ARM).
func TestParseVMStatPageSize(t *testing.T) {
	out := `Mach VM page size of 4096 bytes: 16KB in ARM, 4KB on Intel
Pages active:                          100.`
	got, pageSize := parseVMStat(out)
	if got != 100 || pageSize != 4096 {
		t.Fatalf("parseVMStat = %d/%d, want 100/4096", got, pageSize)
	}
}

func TestSysctlError(t *testing.T) {
	if _, err := sysctlUint64(context.Background(), "hw.doesnotexist"); err == nil {
		t.Fatal("expected error for unknown sysctl")
	}
}
