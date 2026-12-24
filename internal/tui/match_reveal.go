package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

// matchesIn counts the marked matches of a message; zero while it has
// not been marked.
func (t *transcriptState) matchesIn(seq int) int {
	return strings.Count(t.marked[seq], index.MatchStart)
}

// revealInMessage scrolls to the current match within its message and
// says which one it is. Without marks it does nothing, leaving the
// message itself in view; they may still arrive. It runs again after a
// resize, which rewraps the lines, until the user moves.
func (m *appModel) revealInMessage(t *transcriptState) {
	msg, ok := t.current()
	if !t.reveal || !ok || len(t.matches) == 0 || msg.Seq != t.matches[t.matchPos] {
		return
	}
	n := t.matchesIn(msg.Seq)
	if n == 0 {
		return
	}
	if t.matchIn < 0 || t.matchIn >= n {
		t.matchIn = n - 1
	}
	if n > 1 {
		t.status = fmt.Sprintf("Match %d of %d · %d of %d in this message", t.matchPos+1, len(t.matches), t.matchIn+1, n)
	}
	w, h, _, _ := m.viewport()
	height := m.transcriptBodyHeight(t, w, h)
	layout := m.layoutTranscript(t, w)
	line := layout.cursorLine + matchLine(layout.blocks[t.cursor], sanitizeText(t.marked[msg.Seq]), t.matchIn)
	base := scrollStart(layout.total(), layout.cursorLine-height/2, height)
	top := scrollStart(layout.total(), base+t.lineScroll, height)
	if line < top || line >= top+height {
		top = scrollStart(layout.total(), line-height/2, height)
	}
	t.lineScroll = top - base
}

// matchLine is the line of a rendered message on which its nth marked
// match starts. As in markLines, the two are aligned by counting the
// characters that wrapping does not change.
func matchLine(block []string, marked string, nth int) int {
	parts := strings.SplitN(marked, index.MatchStart, nth+2)
	before := strings.Join(parts[:min(nth+1, len(parts))], "")
	skip := countVisible(strings.ReplaceAll(before, index.MatchEnd, ""))
	// The body lies between the heading and the closing blank and rule.
	for i := 1; i < len(block)-2; i++ {
		skip -= countVisible(ansi.Strip(block[i]))
		if skip < 0 {
			return i
		}
	}
	return 0
}

func countVisible(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}
