// Package markdown lays Markdown out for a terminal. It returns rows of
// styled text that say where in the source they came from, and leaves
// colors to the caller.
//
// Text must be cleaned with termtext.Sanitize first. Positions refer to
// the text as given.
package markdown

import (
	"sort"
	"unicode/utf8"
)

// maxSize is the largest text that is formatted.
const maxSize = 256 << 10

// Style says how a span looks. The caller maps it to its theme.
type Style uint16

const (
	Bold Style = 1 << iota
	Italic
	Strike
	Accent
	Muted
	Code  // inline code
	Block // a row of a code block, on its own surface
	Link
	Match // part of a search match
)

// Span is a piece of a row in one style.
type Span struct {
	Text  string
	Style Style
	// Start and End are the source bytes the text stands for. Start is
	// -1 for something that is not in the source, such as a bullet.
	Start, End int
	// Atom marks text that replaces its source, such as "&" for
	// "&amp;". Otherwise Text is the source itself.
	Atom bool
	// URL is the http or https address the text links to.
	URL string
}

// Line is one row.
type Line struct {
	Spans []Span
	// Code is the code block that the row belongs to, counted from 1.
	Code int
}

// Text is the row without styles.
func (l Line) Text() string {
	n := 0
	for _, s := range l.Spans {
		n += len(s.Text)
	}
	b := make([]byte, 0, n)
	for _, s := range l.Spans {
		b = append(b, s.Text...)
	}
	return string(b)
}

// Reason says why a text is shown as its source.
type Reason int

const (
	Formatted Reason = iota
	AsSource         // it was asked for
	TooLarge
	TooSlow
	Incomplete // formatting it would have hidden something
)

// Options say how to lay a text out.
type Options struct {
	Width int // of a row, in cells
	Prose int // the width at which prose wraps, if less than Width
	Keep  bool
	Join  bool // show the lines of a paragraph as one
}

// Layout is a text laid out at one width.
type Layout struct {
	Lines  []Line
	Reason Reason
	src    string
	code   []codeBlock
}

// Range is a part of the source, in bytes.
type Range struct{ Start, End int }

// Format lays src out as Markdown. With Keep, every character of the
// source is shown; otherwise the marks are hidden. A text that is too
// large, or that would take too long, is shown as its source.
func Format(src string, o Options) *Layout {
	o.Width = max(1, o.Width)
	if o.Prose <= 0 || o.Prose > o.Width {
		o.Prose = o.Width
	}
	if len(src) > maxSize {
		return source(src, o, TooLarge)
	}
	d, ok := parse(src)
	if !ok {
		return source(src, o, TooSlow)
	}
	if o.Keep {
		return keep(d, o)
	}
	if l, ok := hide(d, o); ok {
		return l
	}
	return source(src, o, Incomplete)
}

// Source lays src out as it is written.
func Source(src string, width int) *Layout {
	width = max(1, width)
	return source(src, Options{Width: width, Prose: width}, AsSource)
}

// OffsetAt is the source position of the first text on or after a row.
func (l *Layout) OffsetAt(row int) int {
	for i := max(0, row); i < len(l.Lines); i++ {
		if start := l.Lines[i].start(); start >= 0 {
			return start
		}
	}
	return len(l.src)
}

// RowAt is the row that shows a source position, or the last one
// before it.
func (l *Layout) RowAt(offset int) int {
	row := 0
	for i, line := range l.Lines {
		if start := line.start(); start >= 0 && start <= offset {
			row = i
		}
	}
	return row
}

func (l Line) start() int {
	start := -1
	for _, s := range l.Spans {
		if s.Start >= 0 && (start < 0 || s.Start < start) {
			start = s.Start
		}
	}
	return start
}

// Shows reports whether every match can be shown: some of it is on
// screen, and so is every letter and digit in it.
func (l *Layout) Shows(matches []Range) bool {
	if len(matches) == 0 || l.Reason != Formatted {
		return true
	}
	shown := make([]bool, len(l.src))
	for _, line := range l.Lines {
		for _, s := range line.Spans {
			for i := max(0, s.Start); i < s.End; i++ {
				shown[i] = true
			}
		}
	}
	for _, match := range matches {
		some := match.Start >= match.End
		for i, r := range l.src[match.Start:match.End] {
			if shown[match.Start+i] {
				some = true
			} else if isWord(r) {
				return false
			}
		}
		if !some {
			return false
		}
	}
	return true
}

// Rows are the rows that show part of a match, in order.
func (l *Layout) Rows(match Range) []int {
	var rows []int
	for i, line := range l.Lines {
		for _, s := range line.Spans {
			if s.Start >= 0 && s.Start < match.End && s.End > match.Start {
				rows = append(rows, i)
				break
			}
		}
	}
	return rows
}

// Row is a row with the syntax colors of its code block.
func (l *Layout) Row(i int) Line {
	line := l.Lines[i]
	if line.Code == 0 {
		return line
	}
	ranges, styles := l.code[line.Code-1].colors(l.src)
	return line.restyle(ranges, func(i int) Style { return styles[i] })
}

// Mark adds Match to what is inside the matches, which are in order and
// do not overlap.
func (l Line) Mark(matches []Range) Line {
	return l.restyle(matches, func(int) Style { return Match })
}

// Whole widens a part of s to whole characters, which can be more than
// one code point: a letter and its accent are not drawn apart.
func Whole(s string, from, to int) (int, int) {
	ascii := func(at int) bool { return at >= len(s) || s[at] < utf8.RuneSelf }
	if ascii(from) && ascii(to) {
		return from, to // what combines is not ASCII
	}
	for at := 0; at < to; {
		size, _ := next(s[at:])
		if at <= from && from < at+size {
			from = at
		}
		if at += size; at >= to {
			return from, at
		}
	}
	return from, to
}

// restyle cuts the spans of a line at the borders of ranges and adds a
// style inside each. A replaced text counts as a whole.
func (l Line) restyle(ranges []Range, style func(i int) Style) Line {
	if len(ranges) == 0 {
		return l
	}
	out := Line{Code: l.Code, Spans: make([]Span, 0, len(l.Spans)+2)}
	for _, s := range l.Spans {
		if s.Start < 0 {
			out.Spans = append(out.Spans, s)
			continue
		}
		i := sort.Search(len(ranges), func(i int) bool { return ranges[i].End > s.Start })
		if s.Atom {
			if i < len(ranges) && ranges[i].Start < s.End {
				s.Style |= style(i)
			}
			out.Spans = append(out.Spans, s)
			continue
		}
		for ; i < len(ranges) && ranges[i].Start < s.End; i++ {
			from, to := max(s.Start, ranges[i].Start), min(s.End, ranges[i].End)
			if from >= to {
				continue // inside a character that is marked already
			}
			from, to = Whole(s.Text, from-s.Start, to-s.Start)
			from, to = from+s.Start, to+s.Start
			if from > s.Start {
				out.Spans = append(out.Spans, s.cut(s.Start, from))
			}
			piece := s.cut(from, to)
			piece.Style |= style(i)
			out.Spans = append(out.Spans, piece)
			s = s.cut(to, s.End)
		}
		if s.Text != "" {
			out.Spans = append(out.Spans, s)
		}
	}
	return out
}

// cut is the part of a span from one source position to another.
func (s Span) cut(from, to int) Span {
	s.Text = s.Text[from-s.Start : to-s.Start]
	s.Start, s.End = from, to
	return s
}
