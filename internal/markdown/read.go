package markdown

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Piece is a part of a row, in the order in which the text reads.
type Piece struct {
	Row, Col int // Col counts characters
	Text     string
	// Before is what separates it from the piece before: nothing, a
	// space, or a line break.
	Before string
}

// ornaments are drawn around the text and say nothing.
const ornaments = " •│─┼"

// Read returns what is displayed in reading order. A phrase that wraps
// onto the next row is in one piece after the other, also in a cell of a
// table. Bullets and lines are left out.
func (l *Layout) Read() []Piece {
	type part struct {
		Piece
		start, end int
	}
	var parts []part
	for row, line := range l.Lines {
		col := 0
		for i, s := range line.Spans {
			start, end := s.Start, s.End
			if start < 0 {
				start = place(line.Spans, i)
				end = start
			}
			if s.Start >= 0 || start >= 0 && says(line.Spans, i) {
				parts = append(parts, part{Piece{Row: row, Col: col, Text: s.Text}, start, end})
			}
			col += utf8.RuneCountInString(s.Text)
		}
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].start < parts[j].start })
	pieces := make([]Piece, len(parts))
	for i, p := range parts {
		if i > 0 {
			last := parts[i-1].end
			p.Before = separation(l.src[last:max(last, p.start)], p.Text)
			if p.Before == " " && strings.HasSuffix(parts[i-1].Text, " ") {
				p.Before = "" // as after the number of an item
			}
		}
		pieces[i] = p.Piece
	}
	return pieces
}

// says reports whether an added span is more than an ornament. A space
// between an added word and the text belongs to them.
func says(row []Span, i int) bool {
	word := func(s Span) bool { return s.Start < 0 && strings.Trim(s.Text, ornaments) != "" }
	return word(row[i]) || row[i].Text == " " && i > 0 && word(row[i-1]) && i+1 < len(row) && row[i+1].Start >= 0
}

// place is the source position at which an added span reads: after the
// text it is attached to, or else before the next one in its row. It is
// -1 if there is neither.
func place(row []Span, i int) int {
	if i > 0 && row[i-1].Start >= 0 {
		return row[i-1].End
	}
	for _, s := range row[i:] {
		if s.Start >= 0 {
			return s.Start
		}
	}
	return -1
}

// separation is how a text is kept apart on screen from the one before
// it, when this part of the source between them is not shown.
func separation(hidden, text string) string {
	switch {
	case strings.ContainsAny(hidden, "\n|"):
		return "\n"
	case strings.ContainsAny(hidden, " \t"):
		return " "
	case strings.HasSuffix(hidden, "]") && strings.ContainsAny(text[:1], "(["):
		return " " // the address of a link
	}
	return ""
}
