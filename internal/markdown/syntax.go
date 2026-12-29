package markdown

import (
	"strings"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark/text"
)

const (
	// maxCode is the largest code block with syntax colors.
	maxCode = 16 << 10
	// maxCodeTime bounds one block. What comes after it is plain, which
	// changes only its colors.
	maxCodeTime = 30 * time.Millisecond
)

type codeBlock struct {
	language string
	segs     []text.Segment
	ranges   []Range // what has a color, in order
	styles   []Style
	done     bool
}

// colors are worked out when they are first asked for, which is when
// the block is on screen.
func (b *codeBlock) colors(src string) ([]Range, []Style) {
	if !b.done {
		b.done = true
		b.ranges, b.styles = syntax(src, b.language, b.segs)
	}
	return b.ranges, b.styles
}

func syntax(src, language string, segs []text.Segment) (ranges []Range, styles []Style) {
	size := 0
	for _, s := range segs {
		size += s.Len()
	}
	if language == "" || size > maxCode {
		return nil, nil
	}
	lexer := lexers.Get(language)
	if lexer == nil {
		return nil, nil
	}
	var program strings.Builder
	for _, s := range segs {
		program.WriteString(src[s.Start:s.Stop])
	}
	// A lexer that fails costs only the colors.
	defer func() {
		if recover() != nil {
			ranges, styles = nil, nil
		}
	}()
	next, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root", Nested: true}, program.String())
	if err != nil {
		return nil, nil
	}
	deadline := time.Now().Add(maxCodeTime)
	seg, into := 0, 0 // where the program stands in the source
	for t := next(); t != chroma.EOF; t = next() {
		style := styleOf(t.Type)
		for left := len(t.Value); left > 0 && seg < len(segs); {
			n := min(left, segs[seg].Len()-into)
			if from := segs[seg].Start + into; style != 0 && n > 0 {
				if last := len(ranges) - 1; last >= 0 && styles[last] == style && ranges[last].End == from {
					ranges[last].End += n
				} else {
					ranges, styles = append(ranges, Range{from, from + n}), append(styles, style)
				}
			}
			if left, into = left-n, into+n; into >= segs[seg].Len() {
				seg, into = seg+1, 0
			}
		}
		if time.Now().After(deadline) {
			break
		}
	}
	return ranges, styles
}

func styleOf(t chroma.TokenType) Style {
	switch {
	case t.InCategory(chroma.Keyword), t == chroma.NameTag, t == chroma.OperatorWord:
		return Accent
	case t.InSubCategory(chroma.LiteralString):
		return Link
	case t.InCategory(chroma.Comment) && !t.InSubCategory(chroma.CommentPreproc):
		return Muted
	}
	return 0
}
