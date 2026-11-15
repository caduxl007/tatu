package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// OpMode descreve como a operação foi executada.
type OpMode string

const (
	ModeDryRun    OpMode = "dry-run"
	ModeTrash     OpMode = "trash"
	ModePermanent OpMode = "permanent"
	ModeSkipped   OpMode = "skipped"
)

// OpRecord é uma linha do operations.log (JSONL): toda ação que muda a
// máquina deixa um registro.
type OpRecord struct {
	Time   time.Time `json:"time"`
	Mode   OpMode    `json:"mode"`
	Action string    `json:"action"` // "removed" | "kept" | "refused"
	Path   string    `json:"path"`
	Bytes  int64     `json:"bytes"`
	Reason string    `json:"reason,omitempty"`
}

// OpLog é o log de operações persistente.
type OpLog struct {
	path string
}

// NewOpLog cria o log em ~/Library/Logs/tatu/operations.log.
func NewOpLog() (*OpLog, error) {
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	return NewOpLogAt(filepath.Join(home, "Library", "Logs", "tatu", "operations.log"))
}

// NewOpLogAt cria o log num caminho injetado (embutidores da lib).
func NewOpLogAt(path string) (*OpLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return &OpLog{path: path}, nil
}

// Append escreve um registro. Falha de log avisa, não derruba a operação.
func (l *OpLog) Append(r OpRecord) error {
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("oplog: %w", err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	return enc.Encode(r)
}

// Read retorna todos os registros em ordem cronológica.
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
