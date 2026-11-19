package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Paleta lineless do mini-mascote de terminal (areia dourada, terracota,
// cobre e ardósia — pensada para contrastar limpo tanto em temas escuros
// quanto claros, sem contorno preto serrilhado).
var mascotPalette = map[byte][3]uint8{
	'A': {236, 183, 115}, // areia dourada clara (rosto, orelha, luz)
	'B': {201, 145, 89},  // ocre quente (sombra suave do rosto e patas)
	'J': {158, 110, 72},  // ocre escuro (dobra da pata e cauda)
	'C': {204, 102, 62},  // terracota vivo (escudo frontal)
	'I': {178, 87, 54},   // terracota sombra (colar)
	'E': {200, 123, 74},  // cobre das 3 bandas móveis
	'D': {83, 100, 120},  // ardósia azulada da carapaça
	'K': {34, 38, 46},    // vinco interno entre placas da carapaça
	'F': {56, 31, 27},    // olho expresso escuro
	'G': {255, 255, 255}, // brilho 1px do olho
	'H': {243, 114, 93},  // pontinha coral do focinho
}

// Grade 24x18 do tatu sentado olhando para a direita (renderiza em
// 24 colunas x 9 linhas via half-blocks Unicode ▀/▄/█).
var mascotGrid = [18]string{
	".............AA...BB....",
	".............ABA.BBB....",
	".............ABA.BBB....",
	".............ABABBB.....",
	"..........CCCKABBBBB....",
	".......DDCCCCKBAAABBB...",
	"......EDKCCCCKAAFGABB...",
	".....DEDKCCCCKAAFFAABB..",
	"....EDEEKCCCCCKAAAAAABB.",
	"....EDDEDKCCCCCKAAAAAAHH",
	"...DEEDEEKCCCCCKKKAAAAA.",
	"...DKEEDEDKCCCKBBI......",
	"...DDKEEDEDKKKBBB.......",
	".E.DDDKEEDKBAAABJB......",
	"E.E.DDDKDKABBAA.BB......",
	"J....DDDKAAABBA.B.......",
	"JEDED...AABBBB..........",
	".JEDE..AAAAA.BBB........",
}

// MascotLines retorna as 9 linhas ANSI TrueColor (24 colunas visuais cada)
// do mascote pixel art do tatu usando half-blocks Unicode.
func MascotLines() []string {
	lines := make([]string, 0, len(mascotGrid)/2)
	w := len(mascotGrid[0])
	for y := 0; y < len(mascotGrid); y += 2 {
		var b strings.Builder
		styled := false
		for x := 0; x < w; x++ {
			tc, tok := mascotPalette[mascotGrid[y][x]]
			bc, bok := mascotPalette[mascotGrid[y+1][x]]
			switch {
			case tok && bok:
				if tc == bc {
					fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm█", tc[0], tc[1], tc[2])
				} else {
					fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm\033[48;2;%d;%d;%dm▀",
						tc[0], tc[1], tc[2], bc[0], bc[1], bc[2])
				}
				b.WriteString(Reset)
				styled = false
			case tok && !bok:
				fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm▀", tc[0], tc[1], tc[2])
				styled = true
			case !tok && bok:
				fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm▄", bc[0], bc[1], bc[2])
				styled = true
			default:
				if styled {
					b.WriteString(Reset)
					styled = false
				}
				b.WriteByte(' ')
			}
		}
		if styled {
			b.WriteString(Reset)
		}
		lines = append(lines, b.String())
	}
	return lines
}

// Mascot retorna o sprite ANSI completo terminado em quebra de linha.
func Mascot() string {
	return strings.Join(MascotLines(), "\n") + "\n"
}

func canColorTTY(w io.Writer) bool {
	if !IsTTY(w) {
		return false
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return true
}

// Banner imprime o cabeçalho do tatu: em TTY colorido mostra o mascote
// pixel art olhando para o bloco de identidade; em pipes, redirecionamentos
// ou NO_COLOR emite apenas uma linha de texto puro (sem escapes ANSI).
func Banner(w io.Writer, version string) {
	if !canColorTTY(w) {
		if version != "" {
			fmt.Fprintf(w, "tatu %s — limpeza segura para macOS\n", version)
		} else {
			fmt.Fprintln(w, "tatu — limpeza segura para macOS")
		}
		return
	}

	const (
		sandBold   = "\033[1;38;2;236;183;115m"
		terracotta = "\033[38;2;204;102;62m"
	)
	title := sandBold + "tatu" + Reset
	if version != "" {
		title += " " + terracotta + version + Reset
	}
	info := map[int]string{
		2: title,
		3: "limpeza segura para macOS",
		4: Dim + "─────────────────────────────────────────" + Reset,
		5: Green + "✓" + Reset + " allowlist · " + Green + "✓" + Reset + " fail-closed · " + Green + "✓" + Reset + " preview",
		6: Dim + "stdlib pura · zero dependências · oplog" + Reset,
	}
	fmt.Fprintln(w)
	for i, line := range MascotLines() {
		if txt, ok := info[i]; ok {
			fmt.Fprintf(w, "  %s   %s\n", line, txt)
		} else {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
}
