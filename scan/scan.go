// Package scan mede tamanhos de diretórios de forma concorrente,
// com deadline total e resultado parcial explícito.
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

// Status informa a completude do scan.
type Status string

const (
	StatusComplete    Status = "complete"
	StatusPartial     Status = "partial"     // deadline atingido, dados parciais
	StatusUnavailable Status = "unavailable" // nem conseguiu começar
)

// Entry é um diretório/arquivo medido. ModTime é a atividade MAIS RECENTE
// vista dentro do subtree (não a do próprio diretório): é ela que decide
// idade real para regras tipo "idle há X dias".
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	Files   int64     `json:"files"`
	ModTime time.Time `json:"mod_time,omitempty"`
	// Partial: alguma parte do subtree não pôde ser lida (permissão, sumiu
	// no meio). Tamanho e idade são só da parte legível — nunca decide
	// deleção (regra 8).
	Partial bool `json:"partial,omitempty"`
}

// Result é o relatório de um scan.
type Result struct {
	Path       string  `json:"path"`
	Status     Status  `json:"scan_status"`
	Entries    []Entry `json:"entries"`
	TotalSize  int64   `json:"total_size"`
	TotalFiles int64   `json:"total_files"`
}

// Dir mede um único diretório (tamanho recursivo, sem filhos listados).
func Dir(path string) Entry {
	return DirWithSkips(path, nil)
}

// ProgressFn recebe o running total durante o walk. Chamada a cada
// progressEvery arquivos — o chamador faz o throttle visual.
type ProgressFn func(e Entry)

const progressEvery = 512

// DirWithSkips mede um diretório pulando os subdiretórios (caminhos
// absolutos) listados em skips — usado para não medir duas vezes
// subtrees já reivindicados por targets mais específicos.
func DirWithSkips(path string, skips []string) Entry {
	return DirWithSkipsProgress(context.Background(), path, skips, nil)
}

// DirWithSkipsProgress é DirWithSkips com contexto de cancelamento e
// callback de progresso. Cancelado, devolve o que mediu até ali
// (parcial honesto — fs.SkipAll encerra o walk sem erro).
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
			e.Partial = true // medição continua, mas fica marcada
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

// Tree escaneia os filhos diretos de root concorrentemente com deadline.
// Nunca retorna erro: degrada para partial/unavailable.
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
		sem  = make(chan struct{}, 8) // concorrência limitada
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
			e := DirWithSkipsProgress(ctx, full, nil, nil) // respeita o prazo DENTRO do walk (ADR-005)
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
