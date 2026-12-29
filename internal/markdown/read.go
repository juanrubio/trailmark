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

// Read returns what is displayed in reading order. A phrase that wraps
// onto the next row is in one piece after the other, also in a cell of a
// table; what was added, such as a bullet, is left out.
func (l *Layout) Read() []Piece {
	type part struct {
		Piece
		start, end int
	}
	var parts []part
	for row, line := range l.Lines {
		col := 0
		for _, s := range line.Spans {
			if s.Start >= 0 {
				parts = append(parts, part{Piece{Row: row, Col: col, Text: s.Text}, s.Start, s.End})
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
		}
		pieces[i] = p.Piece
	}
	return pieces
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
