package clean_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/caduxl007/tatu/clean"
)

// Canonical example: build a plan, review it and run it as a dry-run.
// It really runs (examples are tests): it uses a temporary HOME.
func Example() {
	home, _ := os.MkdirTemp("", "tatu-example")
	defer os.RemoveAll(home)
	oldHome, _ := os.UserHomeDir()
	os.Setenv("HOME", home)
	defer os.Setenv("HOME", oldHome)

	// fake cache so the plan has something to measure
	os.MkdirAll(filepath.Join(home, "Library/Caches/Demo"), 0o755)
	os.WriteFile(filepath.Join(home, "Library/Caches/Demo/blob"), make([]byte, 2048), 0o644)

	plan, err := clean.Plan(clean.DefaultTargets())
	if err != nil {
		fmt.Println("error:", err) // unreadable whitelist = fail-closed
		return
	}
	var total int64
	for _, it := range plan {
		if it.Error != "" || it.Whitelisted {
			continue // refusals and whitelisted items are data, not errors
		}
		total += it.Size
	}
	fmt.Println("plan built; eligible bytes > 0:", total > 0)
	// Output: plan built; eligible bytes > 0: true
}

// ExamplePlanWithOpts demonstrates age and injection: only what has been
// idle for more than 30 days enters the plan.
func ExamplePlanWithOpts() {
	home, _ := os.MkdirTemp("", "tatu-age")
	defer os.RemoveAll(home)

	cache := filepath.Join(home, "Library/Caches/Stale")
	os.MkdirAll(cache, 0o755)
	stale := filepath.Join(cache, "old.bin")
	os.WriteFile(stale, make([]byte, 100), 0o644)
	past := time.Now().Add(-40 * 24 * time.Hour)
	os.Chtimes(stale, past, past)
	os.Chtimes(cache, past, past) // creating the directory is activity: it ages too

	opts := clean.Options{HomeDir: home, OlderThan: 30 * 24 * time.Hour}
	plan, err := clean.PlanWithOpts(context.Background(), clean.DefaultTargets(), opts)
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	for _, it := range plan {
		if it.Target.ID == "user-cache" {
			fmt.Println("user-cache eligible:", it.Size == 100)
		}
	}
	// Output: user-cache eligible: true
}
