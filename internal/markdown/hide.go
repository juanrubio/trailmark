package markdown

import (
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	// maxIndent is how deep lists and quotes are indented.
	maxIndent = 8
	// minText is the least width that indenting leaves to the text.
	minText   = 16
	codeStep  = 2
	ruleCells = 10
)

// around is what is drawn on every row inside a quote or a list item.
type around struct {
	first, rest []Span // first is for the next row only
	w           int
}

// hider lays out a document with its marks hidden.
type hider struct {
	d       *document
	src     string
	o       Options
	lines   []Line
	in      []around
	w       int    // of all that is around
	pending []Span // a list marker that has no column of its own
	excused []Range
	code    []codeBlock
}

// hide returns false if something other than marks would not be shown.
func hide(d *document, o Options) (*Layout, bool) {
	h := &hider{d: d, src: string(d.src), o: o}
	h.blocks(d.root)
	h.flush()
	l := &Layout{Lines: h.lines, src: h.src, code: h.code}
	return l, h.complete()
}

// complete reports that nothing but marks is missing from the screen.
func (h *hider) complete() bool {
	shown := make([]bool, len(h.src))
	cover := func(from, to int) {
		for i := max(0, from); i < min(to, len(shown)); i++ {
			shown[i] = true
		}
	}
	for _, l := range h.lines {
		for _, s := range l.Spans {
			cover(s.Start, s.End)
		}
	}
	for _, r := range h.excused {
		cover(r.Start, r.End)
	}
	// These say what the rest of the line is made of.
	dashes, equals := true, true
	for i := len(h.src) - 1; i >= 0; i-- {
		c := h.src[i]
		if c == '\n' {
			dashes, equals = true, true
		}
		if c <= ' ' {
			continue
		}
		if !shown[i] && !isMark(h.src, i, dashes, equals) {
			return false
		}
		dashes = dashes && (c == '-' || c == '|' || c == ':')
		equals = equals && c == '='
	}
	return true
}

// isMark reports whether the character at i can be one that formatting
// takes off the screen, judged by what is next to it. The marks of
// tables, automatic links and numbers are excused where they are drawn.
func isMark(src string, i int, dashes, equals bool) bool {
	before, after := byte('\n'), byte('\n')
	if i > 0 {
		before = src[i-1]
	}
	if i+1 < len(src) {
		after = src[i+1]
	}
	// after a blank, a quote mark or one of these
	follows := func(these string) bool {
		return before == '>' || isBlank(before) || strings.IndexByte(these, before) >= 0
	}
	switch src[i] {
	case '*', '_', '~', '`', '[', ']':
		return true
	case '#':
		return follows("#") && (after == '#' || isBlank(after))
	case '>':
		return follows("")
	case '+':
		return follows("") && isBlank(after)
	case '-':
		return follows("-|:") && (dashes || isBlank(after))
	case ':':
		return follows("-|:") && dashes
	case '=':
		return follows("=") && equals
	case '!':
		return after == '['
	case '(':
		return after == ')'
	case ')':
		return before == '('
	case '\\':
		return util.IsPunct(after)
	}
	return false
}

// emit draws a row inside everything that is around it.
func (h *hider) emit(row []Span, code int) {
	spans := make([]Span, 0, len(h.in)+len(row))
	for i := range h.in {
		if a := &h.in[i]; a.first != nil {
			spans, a.first = append(spans, a.first...), nil
		} else {
			spans = append(spans, a.rest...)
		}
	}
	h.lines = append(h.lines, Line{Spans: append(spans, row...), Code: code})
}

// gap leaves a blank line, unless there is one.
func (h *hider) gap() {
	if n := len(h.lines); n > 0 && strings.Trim(h.lines[n-1].Text(), " │") != "" {
		h.emit(nil, 0)
	}
}

// flush draws a marker that no text followed.
func (h *hider) flush() {
	if h.pending != nil {
		row := h.pending
		h.pending = nil
		h.emit(row, 0)
	}
}

func (h *hider) prose() int { return max(1, h.o.Prose-h.w) }
func (h *hider) full() int  { return max(1, h.o.Width-h.w) }

// flow draws lines of prose.
func (h *hider) flow(lines [][]Span) {
	if h.pending != nil && len(lines) > 0 {
		lines[0] = append(h.pending, lines[0]...)
		h.pending = nil
	}
	for i, line := range lines {
		if len(line) == 0 && i == len(lines)-1 && i > 0 {
			break // the text ended with a line break
		}
		for _, row := range wrap(h.src, line, h.prose()) {
			h.emit(row, 0)
		}
	}
}

// inside draws what is in a quote or list item.
func (h *hider) inside(a around, draw func()) {
	if len(h.in) >= maxIndent || h.prose()-a.w < minText {
		h.flush()
		if a.first != nil {
			h.pending = a.first
		}
		draw()
		h.flush()
		return
	}
	h.in, h.w = append(h.in, a), h.w+a.w
	draw()
	h.flush()
	if h.in[len(h.in)-1].first != nil && a.first != nil {
		h.emit(nil, 0) // an empty item
	}
	h.in, h.w = h.in[:len(h.in)-1], h.w-a.w
}

func (h *hider) inline(n ast.Node, style Style, skip ast.Node) [][]Span {
	in := inliner{d: h.d, src: h.src, join: h.o.Join, segs: n.Lines(), lines: [][]Span{nil}, skip: skip, excused: &h.excused}
	in.children(n, style, "")
	return in.lines
}

// plain draws lines of the source as they are.
func (h *hider) plain(segs []text.Segment, w int) {
	h.flush()
	for _, seg := range segs {
		from, to := seg.Start, trimLine(h.src, seg.Start, seg.Stop)
		spans := verbatim([]Span{blank(seg.Padding, 0)}, h.src, from, to, 0)
		for _, row := range wrap(h.src, spans, w) {
			h.emit(row, 0)
		}
	}
}

// trimLine is where a line of the source ends without its line break.
func trimLine(src string, from, to int) int {
	for to > from && (src[to-1] == '\n' || src[to-1] == '\r') {
		to--
	}
	return to
}

func segments(s *text.Segments) []text.Segment { return s.Sliced(0, s.Len()) }

func (h *hider) blocks(parent ast.Node) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		before := n.PreviousSibling()
		if before != nil && (before.Kind() == ast.KindHeading || n.Kind() == ast.KindHeading || h.blankBefore(n)) {
			h.gap()
		}
		h.block(n)
	}
}

// blankBefore reports a blank line in the source before a block.
func (h *hider) blankBefore(n ast.Node) bool {
	at, ok := h.d.blocks[n]
	if !ok {
		if at = n.Pos(); at < 0 {
			return n.HasBlankPreviousLines()
		}
	}
	end := strings.LastIndexByte(h.src[:min(at, len(h.src))], '\n')
	if end < 0 {
		return false
	}
	start := strings.LastIndexByte(h.src[:end], '\n') + 1
	return strings.Trim(h.src[start:end], " \t\r>") == ""
}

func (h *hider) block(n ast.Node) {
	switch n := n.(type) {
	case *ast.Heading:
		style := Bold
		if n.Level <= 2 {
			style |= Accent
		}
		h.flow(h.inline(n, style, nil))
	case *ast.Paragraph, *ast.TextBlock:
		h.flow(h.inline(n, 0, nil))
	case *ast.ThematicBreak:
		h.flush()
		h.emit([]Span{added(strings.Repeat("─", min(ruleCells, h.prose())), Muted)}, 0)
	case *ast.CodeBlock:
		h.codeRows(segments(n.Lines()), "", nil)
	case *ast.FencedCodeBlock:
		var info *text.Segment
		if n.Info != nil {
			info = &n.Info.Segment
		}
		h.codeRows(segments(n.Lines()), string(n.Language(h.d.src)), info)
	case *ast.HTMLBlock:
		segs := segments(n.Lines())
		if n.HasClosure() {
			segs = append(append([]text.Segment(nil), segs...), n.ClosureLine)
		}
		h.plain(segs, h.prose())
	case *ast.LinkReferenceDefinition:
		h.plain(segments(n.Lines()), h.prose())
	case *ast.Blockquote:
		h.flush()
		bar := []Span{added("│ ", Muted)}
		h.inside(around{rest: bar, w: 2}, func() { h.blocks(n) })
	case *ast.List:
		h.list(n)
	case *extast.Table:
		h.flush()
		h.table(n)
	default:
		h.blocks(n)
	}
}

func (h *hider) list(n *ast.List) {
	cells := 2
	var numbers []string
	if n.IsOrdered() {
		numbers = h.numbers(n)
		for _, s := range numbers {
			cells = max(cells, len(s)+2)
		}
	}
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		if item.PreviousSibling() != nil && h.blankBefore(item) {
			h.gap()
		}
		marker := added("• ", 0)
		if n.IsOrdered() {
			marker = h.number(item, numbers[0]+string(n.Marker), cells)
			numbers = numbers[1:]
		}
		var box ast.Node
		if first := item.FirstChild(); first != nil && first.FirstChild() != nil && first.FirstChild().Kind() == extast.KindTaskCheckBox {
			box = first.FirstChild()
		}
		if box == nil {
			h.inside(around{first: []Span{marker}, rest: []Span{blank(cells, 0)}, w: cells}, func() { h.blocks(item) })
			continue
		}
		// The box takes the place of the bullet.
		at := box.Pos()
		mark := Span{Text: h.src[at : at+3], Start: at, End: at + 3}
		if mark.Text == "[\t]" {
			mark.Text, mark.Atom = "[ ]", true
		}
		row := []Span{mark, blank(1, 0)}
		if n.IsOrdered() {
			row = append([]Span{marker}, row...)
		}
		w := width(row)
		h.inside(around{first: row, rest: []Span{blank(w, 0)}, w: w}, func() {
			first := item.FirstChild()
			h.flow(h.inline(first, 0, box))
			for c := first.NextSibling(); c != nil; c = c.NextSibling() {
				if h.blankBefore(c) {
					h.gap()
				}
				h.block(c)
			}
		})
	}
}

// digits is the end of the number that starts at a position.
func digits(src string, at int) int {
	for at < len(src) && src[at] >= '0' && src[at] <= '9' {
		at++
	}
	return at
}

// numbers are those of an ordered list, as they are written. To give all
// items the same one is a way to leave the counting to the program.
func (h *hider) numbers(n *ast.List) []string {
	var all []string
	count := true
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		s := ""
		if at, ok := h.d.blocks[item]; ok {
			s = h.src[at:digits(h.src, at)]
		}
		all = append(all, s)
		count = count && s == all[0]
	}
	if count && len(all) > 1 || slices.Contains(all, "") {
		for i := range all {
			all[i] = strconv.Itoa(n.Start + i)
		}
	}
	return all
}

// number is the marker of an ordered item. It stands for the one in the
// source if that has the same number.
func (h *hider) number(item ast.Node, s string, cells int) Span {
	if at, ok := h.d.blocks[item]; ok {
		if strings.HasPrefix(h.src[at:], s) {
			return Span{Text: strings.Repeat(" ", max(0, cells-1-len(s))) + s + " ", Start: at, End: at + len(s), Atom: true}
		}
		h.excused = append(h.excused, Range{at, digits(h.src, at) + 1})
	}
	return added(strings.Repeat(" ", max(0, cells-1-len(s)))+s+" ", 0)
}

// codeRows draws a code block on its own surface.
func (h *hider) codeRows(segs []text.Segment, language string, info *text.Segment) {
	h.flush()
	inner := max(1, h.full()-codeStep)
	if info != nil {
		h.surface(verbatim(nil, h.src, info.Start, trimLine(h.src, info.Start, info.Stop), Block|Muted), inner, 0)
	}
	if len(segs) == 0 {
		return
	}
	h.code = append(h.code, codeBlock{language: language, segs: segs})
	for _, seg := range segs {
		spans := verbatim(nil, h.src, seg.Start, trimLine(h.src, seg.Start, seg.Stop), Block)
		if seg.Padding > 0 {
			spans = append([]Span{blank(seg.Padding, Block)}, spans...)
		}
		h.surface(spans, inner, len(h.code))
	}
}

func (h *hider) surface(spans []Span, w, code int) {
	for _, row := range wrap(h.src, spans, w) {
		h.emit(surfaceRow(row, w), code)
	}
}

// surfaceRow indents a row of code and fills the rest of it.
func surfaceRow(row []Span, w int) []Span {
	out := append(make([]Span, 0, len(row)+2), blank(codeStep, Block))
	out = append(out, row...)
	if rest := w - width(row); rest > 0 {
		out = append(out, blank(rest, Block))
	}
	return out
}
