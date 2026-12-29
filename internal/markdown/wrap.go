package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const spaces = "                                                                "

// blank is w cells that are not in the source.
func blank(w int, style Style) Span {
	if w <= len(spaces) {
		return Span{Text: spaces[:max(0, w)], Style: style, Start: -1, End: -1}
	}
	return Span{Text: strings.Repeat(" ", w), Style: style, Start: -1, End: -1}
}

func added(s string, style Style) Span { return Span{Text: s, Style: style, Start: -1, End: -1} }

// next returns the length and width of the first character of s, with
// what combines with it.
func next(s string) (size, width int) {
	if s[0] < utf8.RuneSelf && (len(s) == 1 || s[1] < utf8.RuneSelf) {
		return 1, 1
	}
	cluster, width := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	return max(1, len(cluster)), width
}

func width(spans []Span) int {
	w := 0
	for _, s := range spans {
		w += textWidth(s.Text)
	}
	return w
}

func textWidth(s string) int {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return ansi.StringWidth(s)
		}
	}
	return len(s)
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// join adds bytes from..to of the text of s to dst. What continues the
// last span in the source becomes part of it.
func join(src string, dst []Span, s Span, from, to int) []Span {
	if from >= to {
		return dst
	}
	switch {
	case s.Atom:
		return append(dst, s)
	case s.Start < 0:
		s.Text = s.Text[from:to]
		return append(dst, s)
	}
	s = s.cut(s.Start+from, s.Start+to)
	if n := len(dst); n > 0 {
		if last := &dst[n-1]; !last.Atom && last.End == s.Start && last.Start >= 0 && last.Style == s.Style && last.URL == s.URL {
			last.End = s.End
			last.Text = src[last.Start:last.End]
			return dst
		}
	}
	return append(dst, s)
}

// wrapper breaks a line of text into rows of at most w cells: at
// spaces, after a hyphen between letters, and beside wide characters.
// Words longer than a row are split.
type wrapper struct {
	src               string
	w                 int // width of a row
	rows              [][]Span
	row, gap, word    []Span
	rowW, gapW, wordW int
}

// wrap breaks spans into rows. Spaces where a row breaks are left out.
func wrap(src string, spans []Span, w int) [][]Span {
	f := wrapper{src: src, w: max(1, w)}
	for _, s := range spans {
		if s.Atom {
			if strings.Trim(s.Text, " ") == "" {
				f.place()
				f.gap, f.gapW = append(f.gap, s), f.gapW+len(s.Text)
				continue
			}
			f.word, f.wordW = append(f.word, s), f.wordW+textWidth(s.Text)
			continue
		}
		from := 0
		for at := 0; at < len(s.Text); {
			c := s.Text[at]
			if c == ' ' {
				f.word = join(src, f.word, s, from, at)
				f.place()
				end := at + 1
				for end < len(s.Text) && s.Text[end] == ' ' {
					end++
				}
				f.gap, f.gapW = join(src, f.gap, s, at, end), f.gapW+end-at
				at, from = end, end
				continue
			}
			size, cells := next(s.Text[at:])
			if cells > 1 {
				f.word = join(src, f.word, s, from, at)
				f.place()
				f.word, f.wordW = join(src, f.word, s, at, at+size), cells
				f.place()
				at += size
				from = at
				continue
			}
			f.wordW += cells
			at += size
			if c == '-' && at > 1 && at < len(s.Text) && alphanumeric(s.Text[at-2]) && alphanumeric(s.Text[at]) {
				f.word = join(src, f.word, s, from, at)
				f.place()
				from = at
			}
		}
		f.word = join(src, f.word, s, from, len(s.Text))
	}
	f.place()
	if len(f.row) > 0 || len(f.rows) == 0 {
		f.rows = append(f.rows, f.row)
	}
	return f.rows
}

func alphanumeric(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (f *wrapper) joinAll(dst, spans []Span) []Span {
	for _, s := range spans {
		dst = join(f.src, dst, s, 0, len(s.Text))
	}
	return dst
}

func (f *wrapper) end() {
	f.rows = append(f.rows, f.row)
	f.row, f.rowW = nil, 0
}

// place puts the finished word on this row or the next.
func (f *wrapper) place() {
	if len(f.word) == 0 {
		return
	}
	// A word that is longer than a row starts on this one, if there is
	// room after the spaces.
	if f.rowW > 0 && (f.rowW+f.gapW >= f.w || f.wordW <= f.w && f.rowW+f.gapW+f.wordW > f.w) {
		f.end()
	}
	if f.rowW == 0 && (len(f.rows) > 0 || f.gapW >= f.w) {
		f.gap, f.gapW = nil, 0 // spaces where a row breaks
	}
	f.row, f.rowW = f.joinAll(f.row, f.gap), f.rowW+f.gapW
	f.gap, f.gapW = nil, 0
	if f.rowW+f.wordW <= f.w {
		f.row, f.rowW = f.joinAll(f.row, f.word), f.rowW+f.wordW
	} else {
		f.split()
	}
	f.word, f.wordW = nil, 0
}

// split spreads a word that is longer than a row over several.
func (f *wrapper) split() {
	for _, s := range f.word {
		if s.Atom {
			cells := textWidth(s.Text)
			if f.rowW > 0 && f.rowW+cells > f.w {
				f.end()
			}
			f.row, f.rowW = append(f.row, s), f.rowW+cells
			continue
		}
		from := 0
		for at := 0; at < len(s.Text); {
			size, cells := next(s.Text[at:])
			if f.rowW > 0 && f.rowW+cells > f.w {
				f.row = join(f.src, f.row, s, from, at)
				f.end()
				from = at
			}
			f.rowW += cells
			at += size
		}
		f.row = join(f.src, f.row, s, from, len(s.Text))
	}
}
