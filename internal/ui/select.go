package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// SelectItem é uma linha do picker interativo.
type SelectItem struct {
	Label    string
	Right    string // coluna direita (tamanho etc.)
	Detail   string // linha secundária (bundle id etc.)
	Disabled bool   // visível mas não selecionável (ex.: app rodando)
	Hint     string // motivo do Disabled
}

// SelectResults devolve índices marcados e se houve confirmação.
type SelectResults struct {
	Selected []int
	Aborted  bool
}

// Select abre o picker interativo multi-seleção.
// openTTY abre o terminal de controle (/dev/tty). Funciona mesmo com
// stdin/stdout redirecionados — o stty e a leitura de teclas usam este
// arquivo, não os pipes herdados.
func openTTY() (*os.File, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if !IsTTY(f) {
		f.Close()
		return nil, fmt.Errorf("/dev/tty não é um terminal")
	}
	return f, nil
}

// Teclas: ↑/↓ ou j/k navega, espaço marca, a marca todas as visíveis,
// / digita busca, enter confirma, q/esc/Ctrl-C aborta.
// Requer terminal de controle; sem ele retorna erro — batch programático
// usa flags/JSON.
func Select(w *os.File, title string, items []SelectItem) (*SelectResults, error) {
	if !IsTTY(w) {
		return nil, fmt.Errorf("seleção interativa requer terminal; use --list/--bundle (ou --json) em pipes")
	}
	if len(items) == 0 {
		return &SelectResults{Aborted: true}, nil
	}

	// Terminal de controle: preferimos /dev/tty; se indisponível, o stdin
	// precisa ser TTY (caso clássico). Sem um dos dois, não há como ler.
	tty, err := openTTY()
	if err != nil {
		if !IsTTY(os.Stdin) {
			return nil, fmt.Errorf("seleção interativa requer terminal; use --list/--bundle (ou --json) em pipes")
		}
		tty = os.Stdin
	} else {
		defer tty.Close()
	}

	// Raw mode no terminal de controle (não nos pipes herdados).
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = tty
	if out, serr := stty.CombinedOutput(); serr != nil {
		return nil, fmt.Errorf("stty raw: %v: %s", serr, strings.TrimSpace(string(out)))
	}
	defer func() { exec.Command("stty", "sane").Run() }()

	state := &selectState{title: title, items: items, checked: make([]bool, len(items))}
	buf := make([]byte, 16)
	for {
		renderSelect(w, state)
		n, rerr := tty.Read(buf)
		if rerr != nil || n == 0 {
			return &SelectResults{Aborted: true}, nil
		}
		if handleSelectKey(state, buf[:n]) {
			renderSelect(w, state)
			return selectResultsOf(state, false), nil
		}
	}
}

type selectState struct {
	title   string
	items   []SelectItem
	checked []bool
	cursor  int
	query   string
	search  bool // digitando busca
}

// visible devolve os índices filtrados pela busca corrente.
func (s *selectState) visible() []int {
	var out []int
	q := strings.ToLower(s.query)
	for i, it := range s.items {
		if q == "" ||
			strings.Contains(strings.ToLower(it.Label), q) ||
			strings.Contains(strings.ToLower(it.Detail), q) {
			out = append(out, i)
		}
	}
	return out
}

func selectResultsOf(s *selectState, aborted bool) *SelectResults {
	if aborted {
		return &SelectResults{Aborted: true}
	}
	var sel []int
	for i, c := range s.checked {
		if c {
			sel = append(sel, i)
		}
	}
	return &SelectResults{Selected: sel}
}

// handleSelectKey processa uma tecla; retorna true quando é para sair.
func handleSelectKey(s *selectState, key []byte) bool {
	vis := s.visible()
	if s.search {
		switch {
		case len(key) == 1 && key[0] == 27: // esc sai da busca
			s.search = false
		case len(key) == 1 && key[0] == 13: // enter confirma busca
			s.search = false
		case len(key) == 1 && (key[0] == 127 || key[0] == 8): // backspace
			if len(s.query) > 0 {
				s.query = s.query[:len(s.query)-1]
			}
		case len(key) == 1 && key[0] >= 32 && key[0] < 127:
			s.query += string(key)
		}
		return false
	}
	switch {
	case len(key) >= 3 && key[0] == 27 && key[1] == '[':
		switch key[2] {
		case 'A': // up
			s.moveCursor(vis, -1)
		case 'B': // down
			s.moveCursor(vis, +1)
		}
	case len(key) == 1:
		switch key[0] {
		case 13: // enter
			return true
		case ' ':
			if len(vis) > 0 {
				i := vis[clamp(s.cursor, 0, len(vis)-1)]
				if !s.items[i].Disabled {
					s.checked[i] = !s.checked[i]
				}
			}
		case 'j':
			s.moveCursor(vis, +1)
		case 'k':
			s.moveCursor(vis, -1)
		case 'a':
			for _, i := range vis {
				if !s.items[i].Disabled {
					s.checked[i] = true
				}
			}
		case '/':
			s.search = true
			s.query = ""
		case 'q', 27, 3, 4: // q, esc, Ctrl-C, Ctrl-D
			return true
		case 9: // tab alterna
			if len(vis) > 0 {
				i := vis[clamp(s.cursor, 0, len(vis)-1)]
				if !s.items[i].Disabled {
					s.checked[i] = !s.checked[i]
				}
				s.moveCursor(vis, +1)
			}
		}
	}
	return false
}

func (s *selectState) moveCursor(vis []int, delta int) {
	if len(vis) == 0 {
		return
	}
	// cursor é índice dentro dos visíveis
	s.cursor = clamp(s.cursor+delta, 0, len(vis)-1)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func renderSelect(w *os.File, s *selectState) {
	var b strings.Builder
	b.WriteString("\033[H\033[2J") // limpa
	fmt.Fprintf(&b, "\033[1m%s\033[0m %s\n", s.title,
		Dim+"(espaço marca · a todas · / busca · enter confirma · q sai)"+Reset)

	vis := s.visible()
	nChecked := 0
	for vi, i := range vis {
		it := s.items[i]
		mark := "○"
		if s.checked[i] {
			mark = "●"
			nChecked++
		}
		cursorMark := "  "
		if vi == s.cursor {
			cursorMark = "➤ "
		}
		disabledSuffix := ""
		color := ""
		if it.Disabled {
			disabledSuffix = Dim + "  (" + it.Hint + ")" + Reset
			color = Dim
		}
		fmt.Fprintf(&b, "%s%s%s %s %-36s %12s  %s%s\n",
			cursorMark, color, mark, Reset, it.Label, it.Right, it.Detail, disabledSuffix)
	}
	fmt.Fprintf(&b, "\n %d/%d selecionados%s\n", nChecked, len(s.items), Dim+"· enter para revisar"+Reset)
	if s.search {
		fmt.Fprintf(&b, " busca: %s█\n", s.query)
	}
	fmt.Fprint(w, b.String())
}
