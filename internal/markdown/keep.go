package markdown

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// kind says how a line of the source is laid out with its marks kept.
type kind uint8

const (
	proseLine kind = iota
	codeLine
	tableLine
)

type keptLine struct {
	kind    kind
	from    int // where its text starts, after the marks before it; -1 if unknown
	code    int
	table   *keptTable
	heading bool
	para    int // the paragraph it belongs to, counted from 1
}

// keptTable holds the widths that make the pipes of a table line up.
type keptTable struct {
	widths  []int
	leading bool // some line starts with a pipe
}

type run struct {
	Range
	style Style
	url   string
}

// keeper lays out a document line by line, so that every character of
// the source is shown. The tree only says how the lines look.
type keeper struct {
	d      *document
	src    string
	o      Options
	starts []int // of the lines
	info   []keptLine
	runs   []run
	url    string // of the link whose text is being looked at
	paras  int
	code   []codeBlock
	lines  []Line
}

func keep(d *document, o Options) *Layout {
	k := &keeper{d: d, src: string(d.src), o: o}
	k.starts = lineStarts(k.src)
	k.info = make([]keptLine, len(k.starts))
	for i := range k.info {
		k.info[i].from = -1
	}
	k.block(d.root)
	sort.SliceStable(k.runs, func(i, j int) bool { return k.runs[i].Start < k.runs[j].Start })
	k.layout()
	return &Layout{Lines: k.lines, src: k.src, code: k.code}
}

func lineStarts(src string) []int {
	starts := []int{0}
	for i := range len(src) {
		if src[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func (k *keeper) lineOf(at int) int {
	return max(0, sort.SearchInts(k.starts, at+1)-1)
}

func (k *keeper) end(line int) int {
	if line+1 < len(k.starts) {
		return trimLine(k.src, k.starts[line], k.starts[line+1])
	}
	return len(k.src)
}

// mark gives a part of the source a style. What stands before the text
// of a later line, such as a quote mark, is left out.
func (k *keeper) mark(from, to int, style Style) {
	if from < 0 {
		return
	}
	for l := k.lineOf(from); from < to; {
		end, next := to, to
		if l++; l < len(k.starts) && k.starts[l] < to {
			end, next = k.starts[l], max(k.starts[l], k.info[l].from)
		}
		k.runs = append(k.runs, run{Range{from, end}, style, k.url})
		from = next
	}
}

func (k *keeper) block(n ast.Node) {
	switch n := n.(type) {
	case *ast.Heading:
		k.heading(n)
	case *ast.Paragraph, *ast.TextBlock:
		k.paras++
		for _, seg := range segments(n.Lines()) {
			l := k.lineOf(seg.Start)
			k.info[l] = keptLine{from: seg.Start, para: k.paras}
		}
		k.inline(n, 0)
	case *ast.ThematicBreak:
		if at, ok := k.d.blocks[n]; ok {
			k.mark(at, k.end(k.lineOf(at)), Muted)
		}
	case *ast.CodeBlock:
		k.codeLines(n, "")
	case *ast.FencedCodeBlock:
		k.fences(n)
		k.codeLines(n, string(n.Language(k.d.src)))
	case *extast.Table:
		k.table(n)
	default:
		if n.Type() == ast.TypeBlock || n.Type() == ast.TypeDocument {
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				k.block(c)
			}
		}
	}
}

func (k *keeper) heading(n *ast.Heading) {
	style := Bold
	if n.Level <= 2 {
		style |= Accent
	}
	at, ok := k.d.blocks[n]
	segs := segments(n.Lines())
	if !ok || at >= len(k.src) {
		return
	}
	first, last := k.lineOf(at), k.lineOf(at)
	for _, seg := range segs {
		last = k.lineOf(seg.Start)
		k.info[last] = keptLine{from: seg.Start, heading: true}
	}
	if k.src[at] != '#' && last+1 < len(k.info) {
		last++ // the underline
		k.info[last].from = k.starts[last] + quotes(k.src[k.starts[last]:k.end(last)])
	}
	for l := first; l <= last; l++ {
		k.info[l].heading = true
	}
	k.within(n, at, k.end(last), style)
}

// quotes is the length of the quote marks and spaces before a line.
func quotes(line string) int { return len(line) - len(strings.TrimLeft(line, " \t>")) }

// fences mutes the lines around a code block.
func (k *keeper) fences(n *ast.FencedCodeBlock) {
	at, ok := k.d.blocks[n]
	if !ok || at >= len(k.src) {
		return
	}
	l := k.lineOf(at)
	k.info[l] = keptLine{kind: codeLine, from: at}
	k.mark(at, k.end(l), Block|Muted)
	fence := k.src[at]
	if segs := segments(n.Lines()); len(segs) > 0 {
		l = k.lineOf(segs[len(segs)-1].Start)
	}
	if l++; l < len(k.info) {
		from, to := k.starts[l], k.end(l)
		from += quotes(k.src[from:to])
		if rest := strings.TrimRight(k.src[from:to], " \t"); len(rest) >= 3 && strings.Trim(rest, string(fence)) == "" {
			k.info[l] = keptLine{kind: codeLine, from: from}
			k.mark(from, to, Block|Muted)
		}
	}
}

func (k *keeper) codeLines(n ast.Node, language string) {
	segs := segments(n.Lines())
	if len(segs) == 0 {
		return
	}
	k.code = append(k.code, codeBlock{language: language, segs: segs})
	for _, seg := range segs {
		k.info[k.lineOf(seg.Start)] = keptLine{kind: codeLine, from: seg.Start, code: len(k.code)}
	}
}

func (k *keeper) table(n *extast.Table) {
	t := &keptTable{}
	segs := k.d.tables[n]
	for _, seg := range segs {
		from, to := seg.Start, trimLine(k.src, seg.Start, seg.Stop)
		from += len(k.src[from:to]) - len(strings.TrimLeft(k.src[from:to], " \t"))
		t.leading = t.leading || strings.HasPrefix(k.src[from:to], "|")
		for c, cell := range cells(k.src, from, to) {
			if c == len(t.widths) {
				t.widths = append(t.widths, 0)
			}
			t.widths[c] = max(t.widths[c], width(verbatim(nil, k.src, cell.Start, cell.End, 0)))
		}
	}
	for i, seg := range segs {
		l := k.lineOf(seg.Start)
		from := seg.Start + quotes(k.src[seg.Start:k.end(l)])
		k.info[l] = keptLine{kind: tableLine, from: from, table: t}
		if i == 1 {
			k.mark(from, k.end(l), Muted)
		}
	}
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		style := Style(0)
		if row.Kind() == extast.KindTableHeader {
			style = Bold
		}
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			if segs := segments(cell.Lines()); len(segs) > 0 {
				k.within(cell, segs[0].Start, segs[len(segs)-1].Stop, style)
			}
		}
	}
}

// inline notes the styles inside a block and returns the part of the
// source its text takes, marks included, or -1. Each character is
// marked once, by the innermost element it belongs to: elements can be
// nested thousands deep.
func (k *keeper) inline(n ast.Node, style Style) (from, to int) {
	from, to = -1, -1
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		a, b := k.piece(c, style)
		if a < 0 {
			continue
		}
		if from < 0 {
			from = a
		} else if style != 0 {
			k.mark(to, a, style)
		}
		to = b
	}
	return from, to
}

// within notes the styles of an element that takes a known part of the
// source.
func (k *keeper) within(n ast.Node, from, to int, style Style) {
	a, b := k.inline(n, style)
	if a < 0 {
		a, b = to, to
	}
	if style != 0 {
		k.mark(from, a, style)
		k.mark(b, to, style)
	}
}

func (k *keeper) piece(n ast.Node, style Style) (from, to int) {
	// around is for elements that are known by the text between their
	// marks.
	around := func(marks int, own Style) (int, int) {
		a, b := k.inline(n, style|own)
		if a < 0 {
			return -1, -1
		}
		from, to := max(0, a-marks), min(len(k.src), b+marks)
		k.mark(from, a, style|own)
		k.mark(b, to, style|own)
		return from, to
	}
	switch n := n.(type) {
	case *ast.Text:
		k.mark(n.Segment.Start, n.Segment.Stop, style)
		return n.Segment.Start, n.Segment.Stop
	case *ast.Emphasis:
		if n.Level > 1 {
			return around(n.Level, Bold)
		}
		return around(1, Italic)
	case *extast.Strikethrough:
		a, b := k.inline(n, style|Strike)
		if a < 0 {
			return -1, -1
		}
		marks := 0 // one tilde or two
		for marks < 2 && a > marks && k.src[a-marks-1] == '~' && b+marks < len(k.src) && k.src[b+marks] == '~' {
			marks++
		}
		k.mark(a-marks, a, style|Strike)
		k.mark(b, b+marks, style|Strike)
		return a - marks, b + marks
	case *ast.CodeSpan:
		at, ok := k.d.ends[n]
		if !ok {
			return -1, -1
		}
		k.mark(at.Start, at.End, style|Code)
		return at.Start, at.End
	case *ast.Link, *ast.Image:
		at, ok := k.d.ends[n]
		if !ok || n.Pos() < 0 {
			return -1, -1
		}
		defer func(url string) { k.url = url }(k.url)
		if link, ok := n.(*ast.Link); ok {
			k.url = address(link.Destination)
		}
		k.within(n, n.Pos(), at.End, style|Link)
		return n.Pos(), at.End
	case *ast.AutoLink:
		label := string(n.Label(k.d.src))
		a := n.Pos()
		if a < 0 {
			return -1, -1
		}
		b := a + len(label)
		if !strings.HasPrefix(k.src[a:], label) {
			if k.src[a] == '<' {
				b++
			} else {
				a++
			}
			b++
		}
		defer func(url string) { k.url = url }(k.url)
		k.url = address(n.URL(k.d.src))
		k.mark(a, min(b, len(k.src)), style|Link)
		return a, min(b, len(k.src))
	case *ast.RawHTML:
		if n.Segments.Len() == 0 {
			return -1, -1
		}
		a, b := n.Segments.At(0).Start, n.Segments.At(n.Segments.Len()-1).Stop
		k.mark(a, b, style)
		return a, b
	case *extast.TaskCheckBox:
		return n.Pos(), n.Pos() + 3
	}
	return k.inline(n, style)
}

func (k *keeper) layout() {
	at := 0 // runs before this one are done
	for i := 0; i < len(k.starts); i++ {
		from, to := k.starts[i], k.end(i)
		if i == len(k.starts)-1 && from == to && i > 0 {
			break // the text ends with a line break
		}
		info := k.info[i]
		if info.heading && (i == 0 || !k.info[i-1].heading) {
			k.gap()
		}
		if info.from < 0 || info.from > to {
			info.from = from + quotes(k.src[from:to])
		}
		var spans []Span
		spans, at = k.styled(from, to, at)
		// Lines of one paragraph can be joined if nothing but spaces is
		// between them.
		for k.o.Join && info.para > 0 && i+1 < len(k.starts) && k.info[i+1].para == info.para &&
			strings.TrimSpace(k.src[k.starts[i+1]:k.info[i+1].from]) == "" {
			i++
			spans = append(spans, Span{Text: " ", Start: to, End: k.starts[i], Atom: true})
			var more []Span
			to = k.end(i)
			more, at = k.styled(k.info[i].from, to, at)
			spans = append(spans, more...)
		}
		k.draw(info, spans)
		if info.heading && i+1 < len(k.starts) && !k.info[i+1].heading && k.starts[i+1] < len(k.src) && strings.TrimSpace(k.src[k.starts[i+1]:k.end(i+1)]) != "" {
			k.gap()
		}
	}
}

func (k *keeper) gap() {
	if n := len(k.lines); n > 0 && strings.TrimSpace(k.lines[n-1].Text()) != "" {
		k.lines = append(k.lines, Line{})
	}
}

// styled cuts a line of the source at the borders of the runs.
func (k *keeper) styled(from, to, run int) ([]Span, int) {
	var spans []Span
	info := k.info[k.lineOf(from)]
	at := from
	for ; run < len(k.runs); run++ {
		r := k.runs[run]
		if r.Start >= to {
			break
		}
		if r.End <= at {
			continue
		}
		if r.Start > at {
			spans = k.prefixed(spans, at, r.Start, info.from)
			at = r.Start
		}
		end := min(r.End, to)
		first := len(spans)
		spans = verbatim(spans, k.src, at, end, r.style)
		for i := first; i < len(spans); i++ {
			spans[i].URL = r.url
		}
		if at = end; r.End > to {
			break // it goes on in the next line
		}
	}
	return k.prefixed(spans, at, to, info.from), run
}

// prefixed adds unstyled text, with the quote marks before start muted.
func (k *keeper) prefixed(spans []Span, from, to, start int) []Span {
	if start < 0 {
		start = from + quotes(k.src[from:to])
	}
	for from < min(to, start) {
		at := strings.IndexByte(k.src[from:min(to, start)], '>')
		if at < 0 {
			break
		}
		spans = verbatim(spans, k.src, from, from+at, 0)
		spans = verbatim(spans, k.src, from+at, from+at+1, Muted)
		from += at + 1
	}
	return verbatim(spans, k.src, from, to, 0)
}

// split cuts spans at a source position.
func split(spans []Span, at int) (before, after []Span) {
	for _, s := range spans {
		switch {
		case s.End <= at:
			before = append(before, s)
		case s.Start >= at || s.Atom:
			after = append(after, s)
		default:
			before, after = append(before, s.cut(s.Start, at)), append(after, s.cut(at, s.End))
		}
	}
	return before, after
}

func (k *keeper) draw(info keptLine, spans []Span) {
	prefix, body := split(spans, info.from)
	hang := width(prefix)
	switch info.kind {
	case codeLine:
		if hang+codeStep+minText > k.o.Width {
			break
		}
		w := k.o.Width - hang - codeStep
		for i := range body {
			body[i].Style |= Block
		}
		for i, row := range wrap(k.src, body, w) {
			if i > 0 {
				prefix = []Span{blank(hang, 0)}
			}
			k.lines = append(k.lines, Line{Spans: append(prefix[:len(prefix):len(prefix)], surfaceRow(row, w)...), Code: info.code})
		}
		return
	case tableLine:
		if row, ok := k.tableRow(info, body, k.o.Width-hang); ok {
			k.lines = append(k.lines, Line{Spans: append(prefix, row...)})
			return
		}
	}
	w := k.o.Prose
	if info.kind != proseLine {
		w = k.o.Width
	}
	if hang+indentation(body) > w/2 {
		prefix, body, hang = nil, spans, 0
	}
	for i, row := range wrap(k.src, body, w-hang) {
		if i > 0 && hang > 0 {
			prefix = []Span{blank(hang, 0)}
		}
		k.lines = append(k.lines, Line{Spans: append(prefix[:len(prefix):len(prefix)], row...)})
	}
}

// indentation is the width of the spaces that spans start with.
func indentation(spans []Span) int {
	w := 0
	for _, s := range spans {
		text := strings.TrimLeft(s.Text, " ")
		if w += len(s.Text) - len(text); text != "" {
			break
		}
	}
	return w
}

// tableRow pads the cells of a line so that the pipes line up.
func (k *keeper) tableRow(info keptLine, body []Span, room int) ([]Span, bool) {
	if len(body) == 0 {
		return nil, false
	}
	total := 1
	for _, w := range info.table.widths {
		total += w + 3
	}
	if total > room {
		return nil, false
	}
	to := body[len(body)-1].End
	var out []Span
	at := info.from
	if info.table.leading {
		if k.src[at] == '|' {
			at++
		} else {
			out = append(out, blank(1, 0))
		}
	}
	take := func(until int) { // as it is written, without spaces
		var part []Span
		part, body = split(body, until)
		for _, s := range part {
			if s.Atom {
				continue // a tab
			}
			text := strings.TrimLeft(s.Text, " ")
			s = s.cut(s.End-len(text), s.End)
			if s.Text = strings.TrimRight(s.Text, " "); s.Text != "" {
				s.End = s.Start + len(s.Text)
				out = append(out, s)
			}
		}
	}
	take(at)
	all := cells(k.src, info.from, to)
	for c, cell := range all {
		if c > 0 || info.table.leading {
			out = append(out, blank(1, 0))
		}
		_, body = split(body, cell.Start)
		var text []Span
		text, body = split(body, cell.End)
		out = append(out, text...)
		if rest := info.table.widths[c] - width(text); rest > 0 {
			out = append(out, blank(rest, 0))
		}
		out = append(out, blank(1, 0))
		if c+1 < len(all) {
			take(all[c+1].Start)
		} else {
			take(to)
		}
	}
	return out, true
}

// source lays a text out as it is written: only wrapped, with the rows
// of a line indented as far as its first.
func source(src string, o Options, why Reason) *Layout {
	l := &Layout{Reason: why, src: src}
	starts := lineStarts(src)
	for i, from := range starts {
		to := len(src)
		if i+1 < len(starts) {
			to = trimLine(src, from, starts[i+1])
		} else if from == to && i > 0 {
			break
		}
		text := from + len(src[from:to]) - len(strings.TrimLeft(src[from:to], " \t"))
		indent := verbatim(nil, src, from, text, 0)
		hang := width(indent)
		if hang >= o.Width {
			for _, row := range wrap(src, verbatim(nil, src, from, to, 0), o.Width) {
				l.Lines = append(l.Lines, Line{Spans: row})
			}
			continue
		}
		for j, row := range wrap(src, verbatim(nil, src, text, to, 0), o.Width-hang) {
			if j > 0 && hang > 0 {
				indent = []Span{blank(hang, 0)}
			}
			l.Lines = append(l.Lines, Line{Spans: append(indent[:len(indent):len(indent)], row...)})
		}
	}
	return l
}
