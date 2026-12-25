package report

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultWidth  = 100
	minColWidth   = 8
	minProseWidth = 24
)

func IsTerminal(f *os.File) bool { return ttyWidth(f) > 0 }

var terminalWidth = func(w io.Writer) int {
	if f, ok := w.(*os.File); ok {
		if n := ttyWidth(f); n > 0 {
			return n
		}
	}
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	return defaultWidth
}

func writeTable(w io.Writer, width int, headers []string, rows [][]string) {
	writeTableWidths(w, columnWidths(width, headers, rows), headers, rows)
}

func writeTableWidths(w io.Writer, widths []int, headers []string, rows [][]string) {
	border := func(left, mid, right string) {
		parts := make([]string, len(widths))
		for i, cw := range widths {
			parts[i] = strings.Repeat("─", cw+2)
		}
		fmt.Fprintln(w, left+strings.Join(parts, mid)+right)
	}
	border("┌", "┬", "┐")
	writeRow(w, widths, headers)
	if len(rows) > 0 {
		border("├", "┼", "┤")
	}
	for i, r := range rows {
		if i > 0 {
			border("├", "┼", "┤")
		}
		writeRow(w, widths, r)
	}
	border("└", "┴", "┘")
}

func writeRow(w io.Writer, widths []int, cells []string) {
	wrapped := make([][]string, len(widths))
	height := 0
	for i, cw := range widths {
		wrapped[i] = wrapCell(cells[i], cw)
		height = max(height, len(wrapped[i]))
	}
	for line := 0; line < height; line++ {
		var b strings.Builder
		b.WriteString("│")
		for i, cw := range widths {
			text := ""
			if line < len(wrapped[i]) {
				text = wrapped[i][line]
			}
			b.WriteString(" " + text + strings.Repeat(" ", cw-utf8.RuneCountInString(text)) + " │")
		}
		fmt.Fprintln(w, b.String())
	}
}

func columnWidths(width int, headers []string, rows [][]string) []int {
	natural := make([]int, len(headers))
	for i, h := range headers {
		natural[i] = longestLine(h)
		for _, r := range rows {
			natural[i] = max(natural[i], longestLine(r[i]))
		}
	}
	available := width - 3*len(headers) - 1
	lastCol := len(natural) - 1
	if over := sum(natural) - available; over > 0 && natural[lastCol] > minProseWidth {
		natural[lastCol] -= min(over, natural[lastCol]-minProseWidth)
	}
	order := make([]int, len(natural))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return natural[a] - natural[b] })
	out := make([]int, len(natural))
	for k, i := range order {
		share := max(available/(len(order)-k), minColWidth)
		out[i] = min(natural[i], share)
		available -= out[i]
	}
	return out
}

func sum(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}

func longestLine(s string) int {
	n := 0
	for line := range strings.SplitSeq(s, "\n") {
		n = max(n, utf8.RuneCountInString(line))
	}
	return n
}

func wrapCell(s string, width int) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		out = append(out, wrapLine(line, width)...)
	}
	return out
}

func wrapLine(line string, width int) []string {
	var out []string
	r := []rune(line)
	for len(r) > width {
		cut := width
		for i := width; i > width/2; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, strings.TrimRight(string(r[:cut]), " "))
		r = []rune(strings.TrimLeft(string(r[cut:]), " "))
	}
	return append(out, string(r))
}
