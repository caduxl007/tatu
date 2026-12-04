package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// OpMode describes how the operation was carried out.
type OpMode string

const (
	ModeDryRun    OpMode = "dry-run"
	ModeTrash     OpMode = "trash"
	ModePermanent OpMode = "permanent"
	ModeSkipped   OpMode = "skipped"
)

// OpRecord is one line of operations.log (JSONL): every action that
// changes the machine leaves a record.
type OpRecord struct {
	Time   time.Time `json:"time"`
	Mode   OpMode    `json:"mode"`
	Action string    `json:"action"` // "removed" | "kept" | "refused"
	Path   string    `json:"path"`
	Bytes  int64     `json:"bytes"`
	Reason string    `json:"reason,omitempty"`
}

// OpLog is the persistent operations log. It keeps the first write failure
// (Err): the operation proceeds, but the caller MUST warn (rule 9).
type OpLog struct {
	path string
	mu   sync.Mutex
	err  error
}

// Err returns the first write failure, if any.
func (l *OpLog) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// OpLogDir is the directory of operations.log (~/Library/Logs/tatu). It sits
// INSIDE a cleanable root (~/Library/Logs): clean and the funnel treat it as
// untouchable (ADR-027).
func OpLogDir(homeOpt string) string {
	return filepath.Join(homeOrEnv(homeOpt), "Library", "Logs", "tatu")
}

// NewOpLog creates the log at ~/Library/Logs/tatu/operations.log.
func NewOpLog() (*OpLog, error) {
	if _, err := homeDir(); err != nil {
		return nil, err
	}
	return NewOpLogAt(filepath.Join(OpLogDir(""), "operations.log"))
}

// NewOpLogAt creates the log at an injected path (lib embedders).
func NewOpLogAt(path string) (*OpLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return &OpLog{path: path}, nil
}

// Append writes a record. A log failure warns, it does not abort the operation.
func (l *OpLog) Append(r OpRecord) error {
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	err := l.write(r)
	if err != nil {
		l.mu.Lock()
		if l.err == nil {
			l.err = err
		}
		l.mu.Unlock()
	}
	return err
}

func (l *OpLog) write(r OpRecord) error {
	// 0600: the user's file paths are not meant for other users
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("oplog %s: %w", l.path, err)
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(r); err != nil {
		return fmt.Errorf("oplog %s: %w", l.path, err)
	}
	return nil
}

// Read returns all records in chronological order.
func (l *OpLog) Read() ([]OpRecord, error) {
	data, err := os.ReadFile(l.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recs []OpRecord
	for _, line := range splitLines(data) {
		var r OpRecord
		if json.Unmarshal(line, &r) == nil {
			recs = append(recs, r)
		}
	}
	return recs, nil
}

func splitLines(data []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			out = append(out, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}
