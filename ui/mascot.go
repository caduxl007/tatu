package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Lineless palette of the terminal mini-mascot (golden sand, terracotta,
// copper and slate — designed to contrast cleanly on both dark and light
// themes, with no jagged black outline).
var mascotPalette = map[byte][3]uint8{
	'A': {236, 183, 115}, // light golden sand (face, ear, highlight)
	'B': {201, 145, 89},  // warm ochre (soft shadow of the face and paws)
	'J': {158, 110, 72},  // dark ochre (paw fold and tail)
	'C': {204, 102, 62},  // vivid terracotta (front shield)
	'I': {178, 87, 54},   // shadow terracotta (collar)
	'E': {200, 123, 74},  // copper of the 3 movable bands
	'D': {83, 100, 120},  // bluish slate of the shell
	'K': {34, 38, 46},    // inner crease between shell plates
	'F': {56, 31, 27},    // dark expressive eye
	'G': {255, 255, 255}, // 1px eye highlight
	'H': {243, 114, 93},  // coral tip of the snout
}

// 24x18 grid of the armadillo sitting and looking right (renders in
// 24 columns x 9 rows via Unicode half-blocks ▀/▄/█).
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

// MascotLines returns the 9 ANSI TrueColor lines (24 visual columns each)
// of the armadillo pixel art mascot using Unicode half-blocks.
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

// Mascot returns the complete ANSI sprite ending in a newline.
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

// Banner prints the tatu header: on a color TTY it shows the pixel art
// mascot looking at the identity block; on pipes, redirects or NO_COLOR it
// emits only a plain text line (no ANSI escapes).
func Banner(w io.Writer, version string) {
	if !canColorTTY(w) {
		if version != "" {
			fmt.Fprintf(w, "tatu %s — safe cleanup for macOS\n", version)
		} else {
			fmt.Fprintln(w, "tatu — safe cleanup for macOS")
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
		3: "safe cleanup for macOS",
		4: Dim + "─────────────────────────────────────────" + Reset,
		5: Green + "✓" + Reset + " allowlist · " + Green + "✓" + Reset + " fail-closed · " + Green + "✓" + Reset + " preview",
		6: Dim + "pure stdlib · zero dependencies · oplog" + Reset,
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
