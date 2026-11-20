package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/caduxl007/tatu/clean"
)

// A stdlib não parseia "30d"; o flag próprio aceita d/w além de s…h.
func TestDurationFlag(t *testing.T) {
	cases := map[string]time.Duration{
		"30d":    30 * 24 * time.Hour,
		"2w":     14 * 24 * time.Hour,
		"1d":     24 * time.Hour,
		"48h":    48 * time.Hour,
		"90m":    90 * time.Minute,
		"10s":    10 * time.Second,
		"1w2d":   0, // composto não suportado: erro
		"banana": 0,
		"":       0,
	}
	for in, want := range cases {
		var d durationFlag
		err := d.Set(in)
		if want == 0 && in != "10s" {
			if err == nil {
				t.Errorf("%q deveria falhar", in)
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

// planTotal soma apenas itens elegíveis (recusado/whitelisted fora).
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

// Em pipe/buffer, usageTo não emite escapes ANSI do mascote.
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

// Duração negativa passava pelo time.ParseDuration ("-24h") e, no purge,
// cutoff no futuro = TODO artifact elegível, inclusive projeto em uso.
func TestDurationFlagRejectsNegative(t *testing.T) {
	for _, in := range []string{"-24h", "-1s", "-1d"} {
		var d durationFlag
		if err := d.Set(in); err == nil {
			t.Errorf("%q deveria ser recusado", in)
		}
	}
}

func TestPurgeRefusesAgeBelowMinimum(t *testing.T) {
	hermeticCLI(t)
	stdinPipe(t)
	for _, age := range []string{"0s", "30m"} {
		err := cmdPurge([]string{"--older-than", age, "--dry-run", "--json"})
		if err == nil || !strings.Contains(err.Error(), "mínimo") {
			t.Errorf("--older-than %s deveria ser recusado (proteção de idade desligada), err=%v", age, err)
		}
	}
}
