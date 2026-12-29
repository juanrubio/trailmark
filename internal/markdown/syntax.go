package markdown

import (
	"strings"
	"sync"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark/text"
)

const (
	// maxCode is the largest code block with syntax colors.
	maxCode = 16 << 10
	// maxCodeLine is the longest line in such a block. The clock is only
	// read between two tokens, and one token can take long to find in a
	// long line.
	maxCodeLine = 2000
	// maxBlanks is the most blanks in a row: some lexers take time that
	// grows with their square.
	maxBlanks = 500
	// maxCodeTime bounds one block. What comes after it is plain, which
	// changes only its colors.
	maxCodeTime = 30 * time.Millisecond
)

// languages has the lexers by name, alias and file extension, in lower
// case. The library finds the first two fast, but goes through all file
// patterns for a name it does not know, which takes 10 ms.
var languages = sync.OnceValue(func() map[string]chroma.Lexer {
	found := map[string]chroma.Lexer{}
	add := func(name string, l chroma.Lexer) {
		name = strings.ToLower(name)
		if old, ok := found[name]; !ok || l.Config().Priority > old.Config().Priority {
			found[name] = l
		}
	}
	all := lexers.GlobalLexerRegistry.Lexers
	for _, l := range all {
		for _, pattern := range l.Config().Filenames {
			if name := strings.TrimPrefix(pattern, "*."); !strings.ContainsAny(name, "*?[") {
				add(name, l)
			}
		}
	}
	// A name goes before an alias, and an alias before an extension.
	for _, l := range all {
		for _, alias := range l.Config().Aliases {
			found[strings.ToLower(alias)] = l
		}
	}
	for _, l := range all {
		found[strings.ToLower(l.Config().Name)] = l
	}
	return found
})

type codeBlock struct {
	language string
	segs     []text.Segment
	ranges   []Range // what has a color, in order
	styles   []Style
	done     bool
}

func lexerFor(name string) chroma.Lexer { return languages()[strings.ToLower(name)] }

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
	size, longest := 0, 0
	for _, s := range segs {
		size, longest = size+s.Len(), max(longest, s.Len())
	}
	if language == "" || size > maxCode || longest > maxCodeLine {
		return nil, nil
	}
	lexer := lexerFor(language)
	if lexer == nil {
		return nil, nil
	}
	var program strings.Builder
	blanks := 0
	for _, s := range segs {
		for i := s.Start; i < s.Stop; i++ {
			if blanks++; src[i] > ' ' {
				blanks = 0
			} else if blanks > maxBlanks {
				return nil, nil
			}
		}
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
