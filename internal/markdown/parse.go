package markdown

import (
	"bytes"
	"strings"
	"sync"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Some short texts take the parser seconds: its time can grow with the
// square of the input. So every parser below runs behind one that counts
// the work about to be done, and stops when there is too much of it.
// Counting gives the same result on every machine.
const (
	// maxWork is about 60 ms: one unit is roughly 6 ns.
	maxWork = 10_000_000
	// Asking a parser is cheap; what it makes costs more.
	askBlock, makeBlock   = 40, 300
	askInline, makeInline = 25, 150
	lineWork              = 80

	maxTableCells = 20_000
	// maxDepth bounds how deep blocks may nest, and maxOpen how many
	// brackets or emphasis marks may wait for their partner.
	maxDepth = 200
	maxOpen  = 1000
)

type tooSlow struct{}

// document is a parsed text with the positions the parser knows but does
// not keep.
type document struct {
	src    []byte
	root   ast.Node
	blocks map[ast.Node]int            // first character of a block, its marker included
	ends   map[ast.Node]Range          // of links and images: from their "]" to their end
	tables map[ast.Node][]text.Segment // the lines of a table
	work   int                         // counted so far
	inline inlineState
}

var (
	documentKey = parser.NewContextKey()
	newParser   = sync.OnceValue(func() parser.Parser {
		var blocks, inlines, paragraphs []util.PrioritizedValue
		for _, p := range parser.DefaultBlockParsers() {
			blocks = append(blocks, util.Prioritized(blockGuard{p.Value.(parser.BlockParser)}, p.Priority))
		}
		all := append(parser.DefaultInlineParsers(),
			util.Prioritized(extension.NewStrikethroughParser(), 500),
			util.Prioritized(extension.NewTaskCheckBoxParser(), 0),
			util.Prioritized(extension.NewLinkifyParser(), 999))
		for _, p := range all {
			inlines = append(inlines, util.Prioritized(inlineGuard{p.Value.(parser.InlineParser)}, p.Priority))
		}
		for _, p := range append(parser.DefaultParagraphTransformers(),
			util.Prioritized(extension.NewTableParagraphTransformer(), 200)) {
			paragraphs = append(paragraphs, util.Prioritized(paragraphGuard{p.Value.(parser.ParagraphTransformer)}, p.Priority))
		}
		return parser.NewParser(
			parser.WithBlockParsers(blocks...),
			parser.WithInlineParsers(inlines...),
			parser.WithParagraphTransformers(paragraphs...),
		)
	})
)

// parse returns false if the text would take too long.
func parse(src string) (d *document, ok bool) {
	// Each of these makes a piece of its own.
	pieces := strings.Count(src, "\\") + strings.Count(src, "&")
	d = &document{src: []byte(src), blocks: map[ast.Node]int{}, ends: map[ast.Node]Range{}, tables: map[ast.Node][]text.Segment{}}
	defer func() {
		if r := recover(); r != nil {
			if _, slow := r.(tooSlow); !slow {
				panic(r)
			}
			d, ok = nil, false
		}
	}()
	d.charge(40 * pieces)
	pc := parser.NewContext()
	pc.Set(documentKey, d)
	d.root = newParser().Parse(text.NewReader(d.src), parser.WithContext(pc))
	return d, true
}

func (d *document) charge(work int) {
	if d.work += work; d.work > maxWork {
		panic(tooSlow{})
	}
}

// blockGuard counts what a block parser does and notes where its blocks
// start.
type blockGuard struct{ parser.BlockParser }

func (g blockGuard) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	d := pc.Get(documentKey).(*document)
	d.charge(askBlock)
	_, line := reader.PeekLine()
	at := line.Start + max(0, pc.BlockOffset()-line.Padding)
	node, state := g.BlockParser.Open(parent, reader, pc)
	if node != nil {
		d.charge(makeBlock)
		d.blocks[node] = at
		depth := 0
		for p := parent; p != nil; p = p.Parent() {
			if depth++; depth > maxDepth {
				panic(tooSlow{})
			}
		}
	}
	return node, state
}

func (g blockGuard) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	pc.Get(documentKey).(*document).charge(askBlock)
	return g.BlockParser.Continue(node, reader, pc)
}

// inlineGuard counts what an inline parser did and notes where links
// end.
type inlineGuard struct{ parser.InlineParser }

func (g inlineGuard) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	d := pc.Get(documentKey).(*document)
	line, at := block.PeekLine()
	node := g.InlineParser.Parse(parent, block, pc)
	_, end := block.Position()
	d.charge(askInline)
	d.count(parent, node, line, at.Start, end.Start)
	switch node.(type) {
	case *ast.Link, *ast.Image:
		d.ends[node] = Range{at.Start, d.backTo(end.Start, at.Start, ")]")}
	case *ast.CodeSpan:
		d.ends[node] = Range{at.Start, d.backTo(end.Start, at.Start, "`")}
	}
	return node
}

// inlineState follows what the inline parsers have to go through again:
// brackets and emphasis marks that have no partner yet.
type inlineState struct {
	parent   ast.Node // the block they are in
	nodes    int      // found in it
	brackets []bracket
	marks    []emphasisMark
}

type bracket struct{ at, nodes, marks int }

type emphasisMark struct {
	char           byte
	full, left     int // characters in all, and without a partner
	opens, matches bool
}

// count charges for one call of an inline parser that started at a
// position and read up to end.
func (d *document) count(parent, node ast.Node, line []byte, at, end int) {
	s := &d.inline
	if s.parent != parent {
		*s = inlineState{parent: parent, brackets: s.brackets[:0], marks: s.marks[:0]}
	}
	rest := 0
	if lines := parent.Lines(); lines.Len() > 0 {
		rest = lines.At(lines.Len()-1).Stop - at
	}
	if node != nil {
		s.nodes++
		d.charge(makeInline)
	}
	switch c := line[0]; c {
	case '*', '_', '~':
		if mark, ok := node.(*parser.Delimiter); ok {
			d.pair(mark)
		}
	case '[', '!':
		if node != nil {
			if s.brackets = append(s.brackets, bracket{at, s.nodes, len(s.marks)}); len(s.brackets) > maxOpen {
				panic(tooSlow{})
			}
		}
	case ']':
		last := len(s.brackets) - 1
		if last < 0 {
			return
		}
		open := s.brackets[last]
		s.brackets = s.brackets[:last]
		// It looks for a link inside, and for the name in the brackets.
		d.charge(s.nodes - open.nodes + min(1000, at-open.at))
		switch {
		case node != nil:
			s.marks = s.marks[:min(open.marks, len(s.marks))]
			d.charge((end - at) / 4)
		case len(line) > 1 && line[1] == '(':
			d.charge(rest / 2)
		case len(line) > 1 && line[1] == '[':
			if next := bytes.IndexAny(line[2:], "[]"); next >= 0 {
				rest = next
			}
			d.charge(rest / 2)
		}
	case '`':
		if node != nil {
			rest = end - at
		}
		d.charge(rest / 32)
	case '<':
		if next := bytes.IndexAny(line[1:], "<>"); next >= 0 {
			rest = next
		}
		d.charge(500 + 4*rest)
	default: // it can only be the start of an address
		if node != nil {
			d.charge(16 * (end - at))
			return
		}
		if next := bytes.IndexByte(line[1:], ' '); next >= 0 {
			rest = next
		}
		d.charge(min(rest, len(line)) / 8)
	}
}

// pair finds the partner of an emphasis mark the way the parser does it
// at the end of the block, and charges for the marks it passes.
func (d *document) pair(n *parser.Delimiter) {
	s := &d.inline
	bottom := 0
	if last := len(s.brackets) - 1; last >= 0 {
		// If the brackets become a link, it cannot pass them.
		bottom = min(s.brackets[last].marks, len(s.marks))
	}
	mark := emphasisMark{char: n.Char, full: n.OriginalLength, left: n.OriginalLength, opens: n.CanOpen, matches: n.CanClose}
	keep := mark.opens
	for mark.matches && mark.left > 0 {
		i, use := len(s.marks)-1, 0
		for ; i >= bottom; i-- {
			if open := s.marks[i]; open.opens && open.char == mark.char {
				keep = true
				if use = open.pairs(mark); use > 0 {
					break
				}
			}
		}
		d.charge(len(s.marks) - i)
		if use == 0 {
			break
		}
		s.marks = s.marks[:i+1]
		if s.marks[i].left -= use; s.marks[i].left == 0 {
			s.marks = s.marks[:i]
		}
		mark.left -= use
	}
	if keep && mark.left > 0 {
		if s.marks = append(s.marks, mark); len(s.marks) > maxOpen {
			panic(tooSlow{})
		}
	}
}

// pairs is how many characters of two marks belong together.
func (m emphasisMark) pairs(with emphasisMark) int {
	switch {
	case (m.matches || with.opens) && (m.full+with.full)%3 == 0 && with.full%3 != 0:
		return 0
	case m.left >= 2 && with.left >= 2:
		return 2
	}
	return 1
}

// CloseBlock passes on what some inline parsers ask for.
func (g inlineGuard) CloseBlock(parent ast.Node, block text.Reader, pc parser.Context) {
	if c, ok := g.InlineParser.(parser.CloseBlocker); ok {
		c.CloseBlock(parent, block, pc)
	}
}

// backTo moves end back to just after one of the closers: a parser that
// reaches the end of a line stands at the start of the next.
func (d *document) backTo(end, start int, closers string) int {
	for i := min(end, len(d.src)); i > start; i-- {
		for j := range len(closers) {
			if d.src[i-1] == closers[j] {
				return i
			}
		}
	}
	return end
}

// paragraphGuard counts the cells of a table before it is made, and
// keeps its lines.
type paragraphGuard struct{ parser.ParagraphTransformer }

func (g paragraphGuard) Transform(node *ast.Paragraph, reader text.Reader, pc parser.Context) {
	d := pc.Get(documentKey).(*document)
	lines := append([]text.Segment(nil), node.Lines().Sliced(0, node.Lines().Len())...)
	parent, before := node.Parent(), node.PreviousSibling()
	for i, line := range lines {
		d.charge(lineWork + line.Len()/4)
		if start := line.TrimLeftSpace(d.src).Start; start < len(d.src) && d.src[start] == '[' {
			d.charge(len(lines) / 4) // taking a definition out moves the rest
		}
		if i > 0 {
			if columns := delimiters(line.Value(d.src)); columns*(len(lines)-i) > maxTableCells {
				panic(tooSlow{})
			}
		}
	}
	at, known := d.blocks[node]
	g.ParagraphTransformer.Transform(node, reader, pc)
	next := parent.FirstChild()
	if before != nil {
		next = before.NextSibling()
	}
	for ; next != nil; next = next.NextSibling() {
		if next.Kind() == extast.KindTable && d.tables[next] == nil {
			for i, line := range lines {
				if line.Start == next.Pos() {
					d.tables[next] = lines[i:]
					d.charge(makeInline * len(lines[i:]) * len(next.(*extast.Table).Alignments))
				}
			}
		}
		if _, ok := d.blocks[next]; !ok && known {
			d.blocks[next] = at
		}
	}
}

// delimiters is the number of columns of a table's delimiter row, or 0
// for any other line.
func delimiters(line []byte) int {
	columns, dashes := 1, 0
	for _, c := range bytes.Trim(bytes.TrimSpace(line), "|") {
		switch c {
		case '|':
			columns++
		case '-':
			dashes++
		case ':', ' ', '\t', '\n', '\r':
		default:
			return 0
		}
	}
	if dashes == 0 {
		return 0
	}
	return columns
}
