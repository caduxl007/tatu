// Package ui fornece feedback de terminal animado (spinner + seções):
// denso, uma tela, atualização ao vivo durante scans.
// TTY-aware: quando a saída é pipe/JSON, animação vira no-op e só o
// resultado final é impresso.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// IsTTY informa se w está ligado a um terminal interativo.
func IsTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// Spinner anima uma linha em stderr enquanto um trabalho roda.
// Thread-safe; métodos em spinner desligado são no-ops baratos.
type Spinner struct {
	w        io.Writer
	tty      bool
	mu       sync.Mutex
	label    string
	suffix   string
	stop     chan struct{}
	done     chan struct{}
	stopped  bool
	frame    int
	lastDraw time.Time
}

// NewSpinner cria e inicia o spinner. label é o trabalho corrente.
func NewSpinner(w io.Writer, label string) *Spinner {
	s := &Spinner{w: w, tty: IsTTY(w), label: label}
	if !s.tty {
		return s
	}
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go s.loop()
	return s
}

func (s *Spinner) loop() {
	defer close(s.done)
	t := time.NewTicker(80 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			fmt.Fprint(s.w, "\r\033[K") // limpa a linha do spinner
			return
		case <-t.C:
			s.draw(true)
		}
	}
}

func (s *Spinner) draw(force bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && time.Since(s.lastDraw) < 80*time.Millisecond {
		return // throttle: chamadas de progresso podem ser por arquivo
	}
	fmt.Fprintf(s.w, "\r\033[K %s %s%s", frames[s.frame%len(frames)], s.label, s.suffix)
	s.frame++
	s.lastDraw = time.Now()
}

// Update muda o trabalho corrente (reinicia a linha).
func (s *Spinner) Update(label string) {
	s.mu.Lock()
	s.label = label
	s.suffix = ""
	s.mu.Unlock()
	if s.tty {
		s.draw(true)
	}
}

// Detail adiciona um sufixo ao vivo (ex.: "12.3GB · 45k files").
func (s *Spinner) Detail(suffix string) {
	if !s.tty {
		return
	}
	s.mu.Lock()
	s.suffix = suffix
	s.mu.Unlock()
	s.draw(false)
}

// Stop encerra a animação sem mensagem final (idempotente).
func (s *Spinner) Stop() {
	s.mu.Lock()
	if !s.tty || s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()
	close(s.stop)
	<-s.done
}

// Success encerra com ✓ (verde), Warn com ◎ (amarelo), Fail com ✗ (vermelho).
func (s *Spinner) finish(mark, color, msg string) {
	s.Stop()
	fmt.Fprintf(s.w, " %s %s\n", color+mark+"\033[0m", msg)
}

func (s *Spinner) Success(msg string) { s.finish("✓", "\033[32m", msg) }
func (s *Spinner) Warn(msg string)    { s.finish("◎", "\033[33m", msg) }
func (s *Spinner) Fail(msg string)    { s.finish("✗", "\033[31m", msg) }

// Section imprime um cabeçalho de seção (➤ Label). Cor só em TTY; o
// texto passa por Safe (pode vir de dado de terceiros).
func Section(w io.Writer, label string) {
	if IsTTY(w) {
		fmt.Fprintf(w, "\n\033[1m➤ %s\033[0m\n", Safe(label))
		return
	}
	fmt.Fprintf(w, "\n➤ %s\n", Safe(label))
}

// Item imprime uma linha de resultado com marca e alinhamento. Nomes de
// app e caminhos vêm de terceiros: tudo passa por Safe.
func Item(w io.Writer, mark, color, label, value, rest string) {
	m := mark
	if IsTTY(w) {
		m = color + mark + "\033[0m"
	}
	fmt.Fprintf(w, " %s %-30s %12s  %s\n", m, Safe(label), Safe(value), Safe(rest))
}

// Safe troca caracteres de controle (ESC, CR, BEL, C1 como U+009B…) por
// "?": um nome de arquivo .app ou caminho com escape repintaria a tela ou o
// prompt de confirmação. Tab vira espaço.
func Safe(s string) string {
	clean := true
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			b.WriteRune('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Cores reutilizáveis.
const (
	Green  = "\033[32m"
	Yellow = "\033[33m"
	Red    = "\033[31m"
	Dim    = "\033[2m"
	Reset  = "\033[0m"
)

// HumanBytes formata bytes de forma legível (alinhado ao CLI).
func HumanBytes(b int64) string {
	const kb, mb, gb = 1 << 10, 1 << 20, 1 << 30
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1fGB", float64(b)/gb)
	case b >= mb:
		return fmt.Sprintf("%.1fMB", float64(b)/mb)
	case b >= kb:
		return fmt.Sprintf("%.1fKB", float64(b)/kb)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

// HumanAge formata idade de forma compacta.
func HumanAge(d time.Duration) string {
	switch {
	case d >= 24*30*time.Hour:
		return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

// TrimHome encurta um caminho trocando o prefixo do HOME por ~.
func TrimHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	return strings.Replace(p, home, "~", 1)
}
