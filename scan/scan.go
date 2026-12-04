// Package scan measures directory sizes concurrently, with an overall
// deadline and an explicit partial result.
package scan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Status reports how complete the scan is.
type Status string

const (
	StatusComplete    Status = "complete"
	StatusPartial     Status = "partial"     // deadline hit, partial data
	StatusUnavailable Status = "unavailable" // could not even start
)

// Entry is a measured directory/file. ModTime is the MOST RECENT activity
// seen inside the subtree (not the directory's own): it is what decides
// real age for rules like "idle for X days".
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	Files   int64     `json:"files"`
	ModTime time.Time `json:"mod_time,omitempty"`
	// Partial: some part of the subtree could not be read (permission,
	// vanished midway). Size and age cover only the readable part — it
	// never drives deletion (rule 8).
	Partial bool `json:"partial,omitempty"`
}

// Result is a scan report.
type Result struct {
	Path       string  `json:"path"`
	Status     Status  `json:"scan_status"`
	Entries    []Entry `json:"entries"`
	TotalSize  int64   `json:"total_size"`
	TotalFiles int64   `json:"total_files"`
}

// Dir measures a single directory (recursive size, children not listed).
func Dir(path string) Entry {
	return DirWithSkips(path, nil)
}

// ProgressFn receives the running total during the walk. Called every
// progressEvery files — the caller does the visual throttling.
type ProgressFn func(e Entry)

const progressEvery = 512

// DirWithSkips measures a directory skipping the subdirectories (absolute
// paths) listed in skips — used to avoid measuring twice subtrees already
// claimed by more specific targets.
func DirWithSkips(path string, skips []string) Entry {
	return DirWithSkipsProgress(context.Background(), path, skips, nil)
}

// DirWithSkipsProgress is DirWithSkips with a cancellation context and a
// progress callback. When cancelled, it returns what it measured so far
// (honest partial — fs.SkipAll ends the walk without an error).
func DirWithSkipsProgress(ctx context.Context, path string, skips []string, onProgress ProgressFn) Entry {
	e := Entry{Name: filepath.Base(path), Path: path, IsDir: true}
	skip := make(map[string]struct{}, len(skips))
	for _, s := range skips {
		skip[s] = struct{}{}
	}
	filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return fs.SkipAll
		}
		if err != nil || d == nil {
			e.Partial = true // measurement continues, but is marked
			return nil
		}
		if p != path {
			if _, ok := skip[p]; ok {
				return fs.SkipDir
			}
		}
		if !d.IsDir() {
			e.Files++
			if info, err := d.Info(); err == nil {
				e.Size += info.Size()
				if info.ModTime().After(e.ModTime) {
					e.ModTime = info.ModTime()
				}
			}
			if onProgress != nil && e.Files%progressEvery == 0 {
				onProgress(e)
			}
		} else if p == path {
			if info, err := d.Info(); err == nil {
				e.ModTime = info.ModTime()
			}
		}
		return nil
	})
	return e
}

// Tree scans the direct children of root concurrently with a deadline.
// It never returns an error: it degrades to partial/unavailable.
func Tree(ctx context.Context, root string, budget time.Duration) *Result {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	res := &Result{Path: root, Status: StatusComplete}
	entries, err := os.ReadDir(root)
	if err != nil {
		res.Status = StatusUnavailable
		return res
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sem  = make(chan struct{}, 8) // bounded concurrency
		done atomic.Bool
	)

	for _, de := range entries {
		full := filepath.Join(root, de.Name())
		wg.Add(1)
		go func(full string, isDir bool) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				if !done.Load() {
					res.Status = StatusPartial
					done.Store(true)
				}
				mu.Unlock()
				return
			}
			if ctx.Err() != nil {
				return
			}
			e := DirWithSkipsProgress(ctx, full, nil, nil) // honours the deadline INSIDE the walk (ADR-005)
			e.IsDir = isDir
			mu.Lock()
			res.Entries = append(res.Entries, e)
			res.TotalSize += e.Size
			res.TotalFiles += e.Files
			mu.Unlock()
		}(full, de.IsDir())
	}
	wg.Wait()
	if ctx.Err() != nil && res.Status == StatusComplete {
		res.Status = StatusPartial
	}
	return res
}
