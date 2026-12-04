package status

import (
	"context"
	"testing"
	"time"
)

// Watch emits snapshots until cancelled; the minimum is respected.
func TestWatchEmitsAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var n int
	start := time.Now()
	err := Watch(ctx, MinInterval, func(s *Snapshot) {
		n++
		if s.Time.IsZero() {
			t.Error("snapshot without a timestamp")
		}
		if n == 3 {
			cancel()
		}
	})
	if err != nil {
		t.Fatalf("Watch returned an error: %v", err)
	}
	if n != 3 {
		t.Fatalf("emitted %d snapshots, want 3", n)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("watch took too long to cancel: %v", elapsed)
	}
}

// An interval below the minimum is clamped (no hang, no hammering).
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

// Slow callback (> interval): ticker and cancellation become ready together
// and select used to pick at random — it emitted AFTER the cancel. Repeats
// to make the race (50% per round) practically certain without the fix.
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
			t.Fatalf("round %d: emitted %d snapshots after cancelling on the first", i, n)
		}
	}
}
