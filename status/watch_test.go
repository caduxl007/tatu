package status

import (
	"context"
	"testing"
	"time"
)

// Watch emite snapshots até cancelamento; mínimo é respeitado.
func TestWatchEmitsAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var n int
	start := time.Now()
	err := Watch(ctx, MinInterval, func(s *Snapshot) {
		n++
		if s.Time.IsZero() {
			t.Error("snapshot sem timestamp")
		}
		if n == 3 {
			cancel()
		}
	})
	if err != nil {
		t.Fatalf("Watch retornou erro: %v", err)
	}
	if n != 3 {
		t.Fatalf("emitidos %d snapshots, want 3", n)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("watch demorou demais para cancelar: %v", elapsed)
	}
}

// Intervalo abaixo do mínimo é clampado (não trava, não hammera).
func TestWatchClampsInterval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var n int
	err := Watch(ctx, time.Microsecond, func(*Snapshot) {
		n++
		if n == 2 {
			cancel()
		}
	})
	if err != nil || n != 2 {
		t.Fatalf("err=%v n=%d, want nil/2", err, n)
	}
}

// Callback lento (> intervalo): ticker e cancelamento ficam prontos juntos
// e o select escolhia ao acaso — emitia DEPOIS do cancel. Repete para
// tornar a corrida (50% por rodada) praticamente certa sem a correção.
func TestWatchNeverEmitsAfterCancel(t *testing.T) {
	for i := 0; i < 8; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		n := 0
		Watch(ctx, MinInterval, func(*Snapshot) {
			n++
			time.Sleep(MinInterval + 50*time.Millisecond)
			cancel()
		})
		if n != 1 {
			t.Fatalf("rodada %d: emitiu %d snapshots após cancelar no primeiro", i, n)
		}
	}
}
