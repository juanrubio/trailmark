package markdown

import (
	"strings"

	extast "github.com/yuin/goldmark/extension/ast"
)

const (
	minColumn = 8
	separator = " │ "
)

// table draws aligned columns, or the source if they do not fit.
func (h *hider) table(n *extast.Table) {
	segs := h.d.tables[n]
	columns := len(n.Alignments)
	for i, seg := range segs {
		// The parser drops cells that the header has no column for.
		if i != 1 && len(cells(h.src, seg.Start, trimLine(h.src, seg.Start, seg.Stop))) > columns {
			h.plain(segs, h.full())
			return
		}
	}
	room := h.full() - (columns-1)*len([]rune(separator))
	if len(segs) == 0 || room < columns {
		h.plain(segs, h.full())
		return
	}
	excused := len(h.excused)
	var rows [][][]Span
	natural := make([]int, columns)
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		style := Style(0)
		if row.Kind() == extast.KindTableHeader {
			style = Bold
		}
		line := make([][]Span, columns)
		c := 0
		for cell := row.FirstChild(); cell != nil && c < columns; cell = cell.NextSibling() {
			for _, part := range h.inline(cell, style, nil) {
				line[c] = append(line[c], part...)
			}
			natural[c] = max(natural[c], width(line[c]))
			c++
		}
		rows = append(rows, line)
	}
	widths, ok := columnWidths(natural, room)
	if !ok {
		h.excused = h.excused[:excused]
		h.plain(segs, h.full())
		return
	}
	for _, seg := range segs {
		for i := seg.Start; i < seg.Stop; i++ {
			if h.src[i] == '|' {
				h.excused = append(h.excused, Range{i, i + 1})
			}
		}
	}
	for i, row := range rows {
		h.tableRow(row, widths, n.Alignments)
		if i == 0 {
			var parts []string
			for _, w := range widths {
				parts = append(parts, strings.Repeat("─", w))
			}
			h.emit([]Span{added(strings.Join(parts, "─┼─"), Muted)}, 0)
		}
	}
}

func (h *hider) tableRow(row [][]Span, widths []int, align []extast.Alignment) {
	wrapped := make([][][]Span, len(row))
	height := 1
	for c, cell := range row {
		wrapped[c] = wrap(h.src, cell, widths[c])
		height = max(height, len(wrapped[c]))
	}
	for i := range height {
		var out []Span
		for c, w := range widths {
			var text []Span
			if i < len(wrapped[c]) {
				text = wrapped[c][i]
			}
			rest, left := w-width(text), 0
			switch align[c] {
			case extast.AlignRight:
				left = rest
			case extast.AlignCenter:
				left = rest / 2
			}
			if c > 0 {
				out = append(out, added(separator, Muted))
			}
			if left > 0 {
				out = append(out, blank(left, 0))
			}
			out = append(out, text...)
			if rest > left && c < len(widths)-1 {
				out = append(out, blank(rest-left, 0))
			}
		}
		h.emit(out, 0)
	}
}

// columnWidths narrows the widest columns until all of them fit. It
// returns false if one would get less than minColumn cells.
func columnWidths(natural []int, room int) ([]int, bool) {
	total, least := 0, 0
	for _, w := range natural {
		total += max(1, w)
		least += min(max(1, w), minColumn)
	}
	widths := make([]int, len(natural))
	if total <= room {
		for i, w := range natural {
			widths[i] = max(1, w)
		}
		return widths, true
	}
	if least > room {
		return nil, false
	}
	// The largest limit at which all columns fit.
	low, high := minColumn, room
	fits := func(limit int) int {
		sum := 0
		for _, w := range natural {
			sum += min(max(1, w), limit)
		}
		return room - sum
	}
	for low < high {
		if mid := (low + high + 1) / 2; fits(mid) >= 0 {
			low = mid
		} else {
			high = mid - 1
		}
	}
	rest := fits(low)
	for i, w := range natural {
		widths[i] = min(max(1, w), low)
		if w > low && rest > 0 {
			widths[i]++
			rest--
		}
	}
	return widths, true
}

// cells are the parts of a table line between its pipes, trimmed. An
// empty one is at the place where its text would be.
func cells(src string, from, to int) []Range {
	for from < to && isBlank(src[from]) {
		from++
	}
	for to > from && isBlank(src[to-1]) {
		to--
	}
	if from < to && src[from] == '|' {
		from++
	}
	if to > from && src[to-1] == '|' {
		to--
	}
	var out []Range
	start := from
	for i := from; i <= to; i++ {
		if i < to && (src[i] != '|' || i > from && src[i-1] == '\\') {
			continue
		}
		if i == to && start == to && len(out) > 0 {
			break
		}
		a, b := start, i
		for a < b && isBlank(src[a]) {
			a++
		}
		for b > a && isBlank(src[b-1]) {
			b--
		}
		out = append(out, Range{a, b})
		start = i + 1
	}
	return out
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
