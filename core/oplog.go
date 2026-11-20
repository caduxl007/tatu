package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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

// OpLog é o log de operações persistente. Guarda a primeira falha de
// escrita (Err): a operação segue, mas quem chamou TEM que avisar (regra 9).
type OpLog struct {
	path string
	mu   sync.Mutex
	err  error
}

// Err devolve a primeira falha de escrita, se houve.
func (l *OpLog) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// OpLogDir é o diretório do operations.log (~/Library/Logs/tatu). Fica
// DENTRO de uma raiz limpável (~/Library/Logs): clean e funil o tratam como
// intocável (ADR-027).
func OpLogDir(homeOpt string) string {
	return filepath.Join(homeOrEnv(homeOpt), "Library", "Logs", "tatu")
}

// NewOpLog cria o log em ~/Library/Logs/tatu/operations.log.
func NewOpLog() (*OpLog, error) {
	if _, err := homeDir(); err != nil {
		return nil, err
	}
	return NewOpLogAt(filepath.Join(OpLogDir(""), "operations.log"))
}

// NewOpLogAt cria o log num caminho injetado (embutidores da lib).
func NewOpLogAt(path string) (*OpLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return &OpLog{path: path}, nil
}

// Append escreve um registro. Falha de log avisa, não derruba a operação.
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
	// 0600: caminhos de arquivos do usuário não são para outros usuários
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
