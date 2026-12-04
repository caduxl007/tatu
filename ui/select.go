package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

// SelectItem is a line of the interactive picker.
type SelectItem struct {
	Label    string
	Right    string // right column (size etc.)
	Detail   string // secondary line (bundle id etc.)
	Disabled bool   // visible but not selectable (e.g. app running)
	Hint     string // reason for Disabled
}

// SelectResults holds the checked indices and whether the user aborted.
type SelectResults struct {
	Selected []int
	Aborted  bool
}

// Select opens the interactive multi-select picker.
// openTTY opens the controlling terminal (/dev/tty). Works even with
// stdin/stdout redirected — stty and key reading use this file, not the
// inherited pipes.
func openTTY() (*os.File, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if !IsTTY(f) {
		f.Close()
		return nil, fmt.Errorf("/dev/tty is not a terminal")
	}
	return f, nil
}

// Keys: ↑/↓ or j/k navigate, space toggles, a checks all visible,
// / types a search, enter confirms, q/esc/Ctrl-C aborts.
// Requires a controlling terminal; without one it returns an error —
// programmatic batch use goes through flags/JSON.
func Select(w *os.File, title string, items []SelectItem) (*SelectResults, error) {
	if !IsTTY(w) {
		return nil, fmt.Errorf("interactive selection requires a terminal; use --list/--bundle (or --json) on pipes")
	}
	if len(items) == 0 {
		return &SelectResults{Aborted: true}, nil
	}

	// Controlling terminal: we prefer /dev/tty; if unavailable, stdin must
	// be a TTY (the classic case). Without either, there is no way to read.
	tty, err := openTTY()
	if err != nil {
		if !IsTTY(os.Stdin) {
			return nil, fmt.Errorf("interactive selection requires a terminal; use --list/--bundle (or --json) on pipes")
		}
		tty = os.Stdin
	} else {
		defer tty.Close()
	}

	// Raw mode on the controlling terminal (not on the inherited pipes).
	// raw and sane use the SAME fd — restoring without the tty leaves the
	// terminal in raw mode after exit (a "laggy" shell is the symptom).
	sttyRaw := exec.Command("stty", "raw", "-echo")
	sttyRaw.Stdin = tty
	if out, serr := sttyRaw.CombinedOutput(); serr != nil {
		return nil, fmt.Errorf("stty raw: %v: %s", serr, strings.TrimSpace(string(out)))
	}
	restore := func() {
		sttySane := exec.Command("stty", "sane")
		sttySane.Stdin = tty
		sttySane.Run()
	}
	defer restore()

	state := &selectState{title: title, items: items, checked: make([]bool, len(items))}
	buf := make([]byte, 16)
	for {
		rows, _ := termSize(tty)
		renderSelect(w, state, rows)
		n, rerr := tty.Read(buf)
		if rerr != nil || n == 0 {
			return &SelectResults{Aborted: true}, nil
		}
		if handleSelectKey(state, buf[:n]) {
			rows, _ := termSize(tty)
			renderSelect(w, state, rows)
			return selectResultsOf(state, state.aborted), nil
		}
	}
}

type selectState struct {
	title   string
	items   []SelectItem
	checked []bool
	cursor  int
	query   string
	search  bool // typing a search
	aborted bool // q/Esc/Ctrl-C/Ctrl-D: cancels, does NOT confirm
}

// visible returns the indices filtered by the current search.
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

// handleSelectKey processes a key; returns true when it is time to exit.
// Exiting has two meanings: enter CONFIRMS (aborted=false), q/Esc/
// Ctrl-C/Ctrl-D ABORTS (aborted=true) — the caller decides via s.aborted.
func handleSelectKey(s *selectState, key []byte) bool {
	vis := s.visible()
	if s.search {
		switch {
		case len(key) == 1 && key[0] == 27: // esc leaves the search
			s.search = false
		case len(key) == 1 && key[0] == 13: // enter confirms the search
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
		case 13: // enter: confirms the current selection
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
		case 'q', 27, 3, 4: // q, esc, Ctrl-C, Ctrl-D: ABORTS
			s.aborted = true
			return true
		case 9: // tab toggles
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
	// cursor is an index within the visible items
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

// winsize/termSize via ioctl TIOCGWINSZ (stdlib syscall + unsafe).
type winsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

func termSize(f *os.File) (rows, cols int) {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(),
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 || ws.Row == 0 {
		return 24, 80
	}
	return int(ws.Row), int(ws.Col)
}

// renderSelect repaints the picker. In raw mode \n does NOT return to
// column 0: every line break is an explicit \r\n, or the screen turns
// into a staircase. The list has a viewport (scrolling window) to fit the
// terminal height — without it, long lists overflow the screen and
// corrupt the redraw.
func renderSelect(w *os.File, s *selectState, rows int) {
	var b strings.Builder
	b.WriteString("\033[H\033[J") // cursor to the top, clear the rest

	vis := s.visible()
	nChecked := 0
	for _, c := range s.checked {
		if c {
			nChecked++
		}
	}

	// viewport: header (1) + footer (2~3) reserve lines
	listHeight := rows - 4
	if listHeight < 3 {
		listHeight = 3
	}
	start := 0
	if len(vis) > listHeight {
		start = clamp(s.cursor-listHeight/2, 0, len(vis)-listHeight)
	}
	end := start + listHeight
	if end > len(vis) {
		end = len(vis)
	}

	fmt.Fprintf(&b, "\r\n\033[1m%s\033[0m %s\r\n", s.title,
		Dim+"(space toggles · a all · / search · enter confirms · q quits)"+Reset)
	if len(vis) == 0 {
		fmt.Fprintf(&b, " %sno results for %q%s\r\n", Dim, s.query, Reset)
	}
	for vi := start; vi < end; vi++ {
		i := vis[vi]
		it := s.items[i]
		mark := "○"
		if s.checked[i] {
			mark = "●"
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
		fmt.Fprintf(&b, "%s%s%s %s %-36s %12s  %s%s\r\n",
			cursorMark, color, mark, Reset, it.Label, it.Right, it.Detail, disabledSuffix)
	}
	if len(vis) > listHeight {
		fmt.Fprintf(&b, " %s… %d–%d of %d (j/k scrolls)%s\r\n", Dim, start+1, end, len(vis), Reset)
	}
	fmt.Fprintf(&b, "\r\n %d/%d selected%s\r\n", nChecked, len(s.items), Dim+"· enter to review"+Reset)
	if s.search {
		fmt.Fprintf(&b, " search: %s█\r\n", s.query)
	}
	fmt.Fprint(w, b.String())
}
