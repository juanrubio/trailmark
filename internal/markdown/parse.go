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
	maxWork       = 6_000_000
	maxTableCells = 20_000
	// maxDepth bounds how deep blocks may nest.
	maxDepth = 200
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
	inline int                         // brackets and emphasis marks in this block
	parent ast.Node                    // the block those are in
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
	d.charge(100)
	_, line := reader.PeekLine()
	at := line.Start + max(0, pc.BlockOffset()-line.Padding)
	node, state := g.BlockParser.Open(parent, reader, pc)
	if node != nil {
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
	pc.Get(documentKey).(*document).charge(100)
	return g.BlockParser.Continue(node, reader, pc)
}

// inlineGuard counts what an inline parser does and notes where links
// end.
type inlineGuard struct{ parser.InlineParser }

func (g inlineGuard) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	d := pc.Get(documentKey).(*document)
	if d.parent != parent {
		d.parent, d.inline = parent, 0
	}
	line, at := block.PeekLine()
	d.charge(100 + d.scanned(line, at.Start, parent.Lines())/8)
	node := g.InlineParser.Parse(parent, block, pc)
	switch node.(type) {
	case *ast.Link, *ast.Image:
		_, end := block.Position()
		d.ends[node] = Range{at.Start, d.backTo(end.Start, at.Start, ")]")}
	case *ast.CodeSpan:
		_, end := block.Position()
		d.ends[node] = Range{at.Start, d.backTo(end.Start, at.Start, "`")}
	}
	return node
}

// scanned is about how many characters an inline parser may look at from
// here.
func (d *document) scanned(line []byte, at int, block *text.Segments) int {
	rest := 0
	if n := block.Len(); n > 0 {
		rest = block.At(n-1).Stop - at
	}
	switch line[0] {
	case '[', '!', '*', '_', '~':
		// Each of these may be compared with all the earlier ones.
		d.inline++
		return 16 * d.inline
	case ']':
		d.inline++
		return 16*d.inline + 2*rest
	case '`', '<':
		return rest
	}
	// What is left can only be the start of an address.
	if end := bytes.IndexByte(line[1:], ' '); end >= 0 {
		return end
	}
	return len(line)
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
		d.charge(100 + line.Len()/4)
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
	for _, c := range line {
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
