package markdown

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/juanrubio/trailmark/internal/termtext"
)

// A tab is four cells wide. A run of tabs is one piece, up to maxTabs.
const (
	tabCells = 4
	maxTabs  = len(spaces) / tabCells
)

// verbatim is a part of the source as it is written, with tabs as
// cells.
func verbatim(dst []Span, src string, from, to int, style Style) []Span {
	for from < to {
		at := strings.IndexByte(src[from:to], '\t')
		if at < 0 {
			return append(dst, Span{Text: src[from:to], Style: style, Start: from, End: to})
		}
		if at > 0 {
			dst = append(dst, Span{Text: src[from : from+at], Style: style, Start: from, End: from + at})
		}
		from += at
		tabs := 1
		for tabs < maxTabs && from+tabs < to && src[from+tabs] == '\t' {
			tabs++
		}
		dst = append(dst, Span{Text: spaces[:tabs*tabCells], Style: style, Start: from, End: from + tabs, Atom: true})
		from += tabs
	}
	return dst
}

// inliner turns the text of one block into lines of spans, with the
// marks hidden.
type inliner struct {
	d     *document
	src   string
	join  bool
	segs  *text.Segments // the lines of the block
	lines [][]Span
	skip  ast.Node // drawn already
	// excused are source bytes that are on screen in another form.
	excused *[]Range
}

func (in *inliner) line() *[]Span { return &in.lines[len(in.lines)-1] }

func (in *inliner) add(s Span) { *in.line() = append(*in.line(), s) }

// breakLine ends a line of the source at offset at.
func (in *inliner) breakLine(at int, style Style, join bool) {
	if join {
		in.add(Span{Text: " ", Style: style, Start: at, End: at + 1, Atom: true})
		return
	}
	in.lines = append(in.lines, nil)
}

func (in *inliner) children(n ast.Node, style Style, url string) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		in.node(c, style, url)
	}
}

func (in *inliner) node(n ast.Node, style Style, url string) {
	if n == in.skip {
		return
	}
	switch n := n.(type) {
	case *ast.Text:
		in.text(n.Segment.Start, n.Segment.Stop, style, url)
		if end := n.Segment.Stop; n.HardLineBreak() && end < len(in.src) && in.src[end] == '\\' {
			// This mark is shown: it is often the end of a path or of a
			// line of a command.
			in.raw(end, end+1, style, url)
		}
		if n.HardLineBreak() || n.SoftLineBreak() {
			in.breakLine(n.Segment.Stop, style, in.join && !n.HardLineBreak())
		}
	case *ast.Emphasis:
		if n.Level > 1 {
			in.children(n, style|Bold, url)
		} else {
			in.children(n, style|Italic, url)
		}
	case *extast.Strikethrough:
		in.children(n, style|Strike, url)
	case *ast.CodeSpan:
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			t, ok := c.(*ast.Text)
			if !ok {
				continue
			}
			from, to := t.Segment.Start, t.Segment.Stop
			newline := to > from && in.src[to-1] == '\n'
			if newline {
				to--
			}
			in.raw(from, to, style|Code, url)
			if newline {
				in.breakLine(to, style|Code, in.join)
			}
		}
	case *ast.Link:
		in.link(n, n.Destination, n.Reference, style, false)
	case *ast.Image:
		in.link(n, n.Destination, n.Reference, style, true)
	case *ast.AutoLink:
		label := n.Label(in.d.src)
		at := n.Pos()
		if at < 0 || !bytes.HasPrefix(in.d.src[at:], label) {
			at++
		}
		end := at + len(label)
		in.raw(at, end, style|Link, address(n.URL(in.d.src)))
		if at > 0 && in.src[at-1] == '<' && end < len(in.src) && in.src[end] == '>' {
			*in.excused = append(*in.excused, Range{at - 1, at}, Range{end, end + 1})
		}
	case *ast.RawHTML:
		for i := range n.Segments.Len() {
			in.written(n.Segments.At(i).Start, n.Segments.At(i).Stop, style)
		}
	case *extast.TaskCheckBox:
		in.raw(n.Pos(), n.Pos()+3, style, url)
		in.add(blank(1, style))
	default:
		in.children(n, style, url)
	}
}

func (in *inliner) raw(from, to int, style Style, url string) {
	line := in.line()
	first := len(*line)
	*line = verbatim(*line, in.src, from, to, style)
	for i := first; i < len(*line); i++ {
		(*line)[i].URL = url
	}
}

// written shows a part of the block as it is, without the marks of what
// the block is in.
func (in *inliner) written(from, to int, style Style) {
	for i := range in.segs.Len() {
		seg := in.segs.At(i)
		a, b := max(from, seg.Start), min(to, seg.Stop)
		if a >= b {
			continue
		}
		newline := in.src[b-1] == '\n'
		if newline {
			b--
		}
		in.raw(a, b, style, "")
		if newline {
			in.breakLine(b, style, in.join)
		}
	}
}

// text shows ordinary text, with escapes and character references
// replaced by what they stand for.
func (in *inliner) text(from, to int, style Style, url string) {
	at := from
	for at < to {
		n := strings.IndexAny(in.src[at:to], "\\&")
		if n < 0 {
			break
		}
		at += n
		if in.src[at] == '\\' {
			if at+1 < to && util.IsPunct(in.src[at+1]) {
				in.raw(from, at, style, url)
				from = at + 1 // the backslash is a mark
				at++
			}
			at++
			continue
		}
		if s, size := reference(in.src[at:to]); size > 0 {
			in.raw(from, at, style, url)
			in.add(Span{Text: s, Style: style, Start: at, End: at + size, Atom: true, URL: url})
			at += size
			from = at
			continue
		}
		at++
	}
	in.raw(from, to, style, url)
}

// reference decodes the character reference at the start of s. One that
// stands for something unsafe or invisible is left as it is typed.
func reference(s string) (string, int) {
	end := strings.IndexByte(s[:min(len(s), 34)], ';')
	if end < 2 {
		return "", 0
	}
	name, out := s[1:end], ""
	if name[0] == '#' {
		digits, base := name[1:], 10
		if len(digits) > 1 && (digits[0] == 'x' || digits[0] == 'X') {
			digits, base = digits[1:], 16
		}
		n, err := strconv.ParseUint(digits, base, 32)
		if err != nil || n > utf8.MaxRune || !utf8.ValidRune(rune(n)) {
			return "", 0
		}
		out = string(rune(n))
	} else if e, ok := util.LookUpHTML5EntityByName(name); ok {
		out = string(e.Characters)
	}
	if out == "" || strings.ContainsAny(out, "\n\t") || termtext.Sanitize(out) != out || textWidth(out) == 0 {
		return "", 0
	}
	return out, end + 1
}

// address is a link target that a terminal may open, or "".
func address(target []byte) string {
	url := string(util.URLEscape(target, true))
	if lower := strings.ToLower(url[:min(len(url), 8)]); !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	for i := range len(url) {
		if url[i] <= ' ' || url[i] >= 0x7f {
			return ""
		}
	}
	return url
}

// link shows the text of a link or image, and after it what the source
// has in the parentheses or brackets that follow.
func (in *inliner) link(n ast.Node, target []byte, ref *ast.ReferenceLink, style Style, image bool) {
	url := address(target)
	if image {
		if n.HasChildren() {
			in.add(added("[image: ", style|Link))
		} else {
			in.add(added("[image", style|Link))
		}
	}
	line, first := len(in.lines)-1, len(*in.line())
	in.children(n, style|Link, url)
	shown := ""
	if line == len(in.lines)-1 {
		shown = Line{Spans: in.lines[line][first:]}.Text()
	}
	if image {
		in.add(added("]", style|Link))
	}
	at, ok := in.d.ends[n]
	if !ok || at.End-at.Start <= 3 {
		return // nothing follows, or an empty pair
	}
	tail := in.src[at.Start+2 : at.End-1]
	if !image && (tail == shown || ref == nil && strings.Trim(tail, "<>") == shown) {
		*in.excused = append(*in.excused, Range{at.Start, at.End})
		return
	}
	in.add(blank(1, style))
	in.written(at.Start+1, at.End, style|Muted)
}
