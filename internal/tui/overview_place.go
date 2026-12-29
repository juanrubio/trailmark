package tui

import "github.com/juanrubio/trailmark/internal/markdown"

// textPlace is the text at a row. For a row without text it is the next
// text, which starts blank rows further down, or the last one if none
// follows, which makes blank negative.
func textPlace(l *markdown.Layout, row int) (offset, blank int) {
	offset = l.OffsetAt(row)
	return offset, l.RowAt(offset) - row
}

// textRow is the row for such a place in another layout of the text.
func textRow(l *markdown.Layout, offset, blank int) int {
	row := l.RowAt(offset)
	if blank < 0 {
		return min(row-blank, len(l.Lines)-1)
	}
	for ; blank > 0 && row > 0 && l.OffsetAt(row-1) == l.OffsetAt(row); blank-- {
		row--
	}
	return row
}

// overviewLayout is how the overview was last laid out. It says which
// text was at the top when the next layout has another width.
type overviewLayout struct {
	path   string
	w, h   int
	source bool
	lines  []string
	blocks []overviewFindBlock
	scroll int
	top    *overviewSpot // kept until the overview is scrolled
}

// overviewSpot is a place in the overview that does not depend on the
// width. To keep it, instead of the row it led to, prevents that every
// change of the width moves the text a little.
type overviewSpot struct {
	block  int
	offset int // in the text of the block
	blank  int // rows from the place to that text, see textPlace
	away   int // rows from its start if negative, from its last row if positive
}

func (l *overviewLayout) spot(row int) *overviewSpot {
	last := 0
	for i, b := range l.blocks {
		if row < b.start {
			return &overviewSpot{block: i, away: row - b.start}
		}
		if row < b.end && b.text != nil {
			offset, blank := textPlace(b.text.body, row-b.start)
			return &overviewSpot{block: i, offset: offset, blank: blank}
		}
		if row < b.end {
			return &overviewSpot{block: i, offset: l.offset(b, row)}
		}
		last = i
	}
	return &overviewSpot{block: last, away: row - l.blocks[last].end + 1}
}

func (l *overviewLayout) row(s *overviewSpot) int {
	b := l.blocks[s.block]
	switch {
	case s.away < 0:
		return b.start + s.away
	case s.away > 0:
		return b.end - 1 + s.away
	case b.text != nil:
		return b.start + textRow(b.text.body, s.offset, s.blank)
	}
	row := b.start
	for _, part := range blockSegments(l.lines, b, b.source) {
		if part.offset <= s.offset {
			row = part.line
		}
	}
	return row
}

// offset is where a row starts in the text of a block.
func (l *overviewLayout) offset(b overviewFindBlock, row int) int {
	for _, part := range blockSegments(l.lines, b, b.source) {
		if part.line == row {
			return part.offset
		}
	}
	return 0
}

// keepOverviewTop scrolls a new layout so that the text at the top of
// the last one is there again, and has a match that was in view shown.
func (m *appModel) keepOverviewTop(now overviewLayout) {
	old := &m.overviewLayout
	same := old.path == now.path && len(old.blocks) == len(now.blocks)
	if same && scrollStart(len(old.lines), m.overviewScroll, old.h) == old.scroll {
		m.overviewScroll, now.top = old.scroll, old.top // no key has moved it
	}
	anew := old.w != now.w || old.source != now.source
	if same && (anew || old.h != now.h) && m.overviewMatchInView() {
		m.overviewFind.reveal = true
	}
	switch {
	case m.overviewScroll == 0 && now.top == nil: // the top stays the top
	case same && anew:
		if now.top == nil {
			now.top = old.spot(m.overviewScroll)
		}
		m.overviewScroll = now.row(now.top)
	case same && len(old.lines) != len(now.lines):
		now.top = nil
	}
	now.scroll = m.overviewScroll
	m.overviewLayout = now
}

// overviewToTop scrolls to the start of the overview.
func (m *appModel) overviewToTop() { m.overviewScroll, m.overviewLayout.top = 0, nil }

// overviewMatchInView reports whether the current match is among the
// rows drawn last.
func (m *appModel) overviewMatchInView() bool {
	f := &m.overviewFind
	if f.query == "" || f.current >= len(f.matches) {
		return false
	}
	line := f.matches[f.current].line
	return line >= m.overviewScroll && line < m.overviewScroll+m.overviewLayout.h
}
