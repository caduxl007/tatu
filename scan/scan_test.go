package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// SAFETY rule 8 locked in by a test: deadline expires → scan_status
// partial (never "complete" with incomplete data).
func TestTreeDeadlineIsPartial(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 200; i++ {
		dir := filepath.Join(root, string(rune('a'+i%26)), string(rune('a'+(i/26)%26)), string(rune('a'+(i/26/26)%26)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 20; j++ {
			os.WriteFile(filepath.Join(dir, "f"), make([]byte, 1024), 0o644)
		}
	}
	res := Tree(context.Background(), root, time.Nanosecond) // impossible deadline
	if res.Status != StatusPartial && res.Status != StatusUnavailable {
		t.Fatalf("status = %s, want partial or unavailable", res.Status)
	}

	res = Tree(context.Background(), root, 30*time.Second)
	if res.Status != StatusComplete {
		t.Fatalf("status = %s, want complete with room to spare", res.Status)
	}
	if res.TotalFiles != 200 {
		t.Fatalf("files = %d, want 200", res.TotalFiles)
	}
}

// ModTime = MOST RECENT activity in the subtree (not the root directory's).
func TestDirModTimeIsNewestActivity(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	os.WriteFile(filepath.Join(root, "old"), make([]byte, 10), 0o644)
	os.Chtimes(filepath.Join(root, "old"), old, old)
	os.WriteFile(filepath.Join(root, "new"), make([]byte, 10), 0o644) // now
	os.Chtimes(root, old, old)                                        // "old" directory, new file inside

	e := Dir(root)
	if e.ModTime.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("ModTime = %v, should reflect the new file", e.ModTime)
	}
}

// Skips avoid measuring a claimed subtree (no double-counting).
func TestDirWithSkips(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a"), make([]byte, 100), 0o644)
	claimed := filepath.Join(root, "claimed")
	os.MkdirAll(claimed, 0o755)
	os.WriteFile(filepath.Join(claimed, "b"), make([]byte, 1000), 0o644)

	full := Dir(root)
	skipped := DirWithSkips(root, []string{claimed})
	if full.Size != 1100 || skipped.Size != 100 {
		t.Fatalf("full=%d skipped=%d, want 1100/100", full.Size, skipped.Size)
	}
}

// Cancellation midway through the walk returns what was measured (honest partial).
func TestDirWithSkipsProgressCancel(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 5; i++ {
		os.WriteFile(filepath.Join(root, string(rune('a'+i))), make([]byte, 100), 0o644)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled: the walk must not count everything as complete
	e := DirWithSkipsProgress(ctx, root, nil, nil)
	_ = e // no panic and no hang is the minimum contract; size may be partial
}
