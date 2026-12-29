package tui

import (
	"fmt"
	"strings"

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
	line := layout.cursorLine + layout.blocks[t.cursor].matchRow(t.matchIn)
	base := scrollStart(layout.total(), layout.cursorLine-height/2, height)
	top := scrollStart(layout.total(), base+t.lineScroll, height)
	if line < top || line >= top+height {
		top = scrollStart(layout.total(), line-height/2, height)
	}
	t.lineScroll = top - base
}
