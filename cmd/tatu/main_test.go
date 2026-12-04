package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/caduxl007/tatu/clean"
)

// The stdlib does not parse "30d"; our own flag accepts d/w besides s…h.
func TestDurationFlag(t *testing.T) {
	cases := map[string]time.Duration{
		"30d":    30 * 24 * time.Hour,
		"2w":     14 * 24 * time.Hour,
		"1d":     24 * time.Hour,
		"48h":    48 * time.Hour,
		"90m":    90 * time.Minute,
		"10s":    10 * time.Second,
		"1w2d":   0, // compound unsupported: error
		"banana": 0,
		"":       0,
	}
	for in, want := range cases {
		var d durationFlag
		err := d.Set(in)
		if want == 0 && in != "10s" {
			if err == nil {
				t.Errorf("%q should fail", in)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if time.Duration(d) != want {
			t.Errorf("%q = %v, want %v", in, time.Duration(d), want)
		}
	}
}

// planTotal sums only eligible items (refused/whitelisted excluded).
func TestPlanTotal(t *testing.T) {
	items := []clean.PlanItem{
		{Size: 100},
		{Size: 50, Error: "refused"},
		{Size: 999, Whitelisted: true},
	}
	if got := planTotal(items); got != 100 {
		t.Fatalf("planTotal = %d, want 100", got)
	}
}

// On a pipe/buffer, usageTo emits no ANSI escapes for the mascot.
func TestUsagePlainWhenPiped(t *testing.T) {
	var buf bytes.Buffer
	usageTo(&buf)
	out := buf.String()
	if strings.Contains(out, "\033[") {
		t.Fatalf("usageTo leaked ANSI escapes on non-TTY: %q", out)
	}
	if !strings.Contains(out, "Usage:") {
		t.Fatalf("expected Usage section, got %q", out)
	}
}

// A negative duration used to pass time.ParseDuration ("-24h") and, in purge,
// a cutoff in the future = EVERY artifact eligible, including projects in use.
func TestDurationFlagRejectsNegative(t *testing.T) {
	for _, in := range []string{"-24h", "-1s", "-1d"} {
		var d durationFlag
		if err := d.Set(in); err == nil {
			t.Errorf("%q should be refused", in)
		}
	}
}

func TestPurgeRefusesAgeBelowMinimum(t *testing.T) {
	hermeticCLI(t)
	stdinPipe(t)
	for _, age := range []string{"0s", "30m"} {
		err := cmdPurge([]string{"--older-than", age, "--dry-run", "--json"})
		if err == nil || !strings.Contains(err.Error(), "minimum") {
			t.Errorf("--older-than %s should be refused (age protection disabled), err=%v", age, err)
		}
	}
}
