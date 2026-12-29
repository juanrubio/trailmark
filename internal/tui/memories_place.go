package tui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/juanrubio/trailmark/internal/memory"
)

// memLayout is how the detail pane was last laid out, as overviewLayout
// is for the overview.
type memLayout struct {
	shown              memShown
	w, h               int
	raw                bool
	lines              []memLine
	bodyStart, bodyEnd int
	scroll             int
	top                *memSpot // kept until the memory is scrolled
}

// memSpot is a place in a memory that depends neither on the width nor
// on whether the source is shown.
type memSpot struct {
	where  memPart
	item   int // the nth text of the details or references
	line   int // of the source
	offset int // in that text or line, or in the formatted text
	blank  int // rows from the place to that text, see textPlace
}

type memPart uint8

const (
	inDetails memPart = iota // or in the references
	inFormatted
	inSource
)

func (l *memLayout) spot(row int) *memSpot {
	row = min(row, len(l.lines)-1)
	at := l.lines[row]
	switch {
	case row < l.bodyStart || row >= l.bodyEnd:
		return &memSpot{where: inDetails, item: at.item, offset: at.at}
	case at.body != nil:
		offset, blank := textPlace(at.body, at.row)
		return &memSpot{where: inFormatted, offset: offset, blank: blank}
	}
	offset := 0
	for i := row - 1; i >= l.bodyStart && l.lines[i].src == at.src; i-- {
		offset += utf8.RuneCountInString(l.lines[i].part)
	}
	return &memSpot{where: inSource, line: at.src, offset: offset}
}

func (l *memLayout) row(s memSpot, e memory.Entry) int {
	if s.where == inDetails {
		row := 0
		for i, line := range l.lines {
			if (i < l.bodyStart || i >= l.bodyEnd) && (line.item < s.item || line.item == s.item && line.at <= s.offset) {
				row = i
			}
		}
		return row
	}
	body := l.lines[l.bodyStart:l.bodyEnd]
	if len(body) == 0 {
		return l.bodyStart
	}
	text := sanitizeText(e.Text)
	first := e.TextLine // the source line on which the text starts
	if first == 0 {
		first = e.StartLine
	}
	if layout := body[0].body; layout != nil {
		if s.where == inSource {
			s.offset = lineOffset(text, s.line-first)
		}
		return l.bodyStart + textRow(layout, s.offset, s.blank)
	}
	if s.where == inFormatted {
		s.line, s.offset = first+strings.Count(text[:min(s.offset, len(text))], "\n"), 0
	}
	row := sort.Search(len(body), func(i int) bool { return body[i].src >= s.line })
	for at := 0; row+1 < len(body) && body[row+1].src == s.line; row++ {
		if at += utf8.RuneCountInString(body[row].part); at > s.offset {
			break
		}
	}
	return l.bodyStart + row
}

// keepMemTop scrolls a new layout so that the text at the top of the
// last one is there again, and has a match that was in view shown.
func (st *memoriesState) keepMemTop(now memLayout, e memory.Entry) {
	old := &st.layout
	same := old.shown == now.shown && len(old.lines) > 0
	if same && scrollStart(len(old.lines), st.detailScroll, old.h) == old.scroll {
		st.detailScroll, now.top = old.scroll, old.top // no key has moved it
	}
	anew := old.w != now.w || old.raw != now.raw
	if same && now.raw && (anew || old.h != now.h) && st.matchInView(e) {
		st.revealPending = true
	}
	switch {
	case st.detailScroll == 0 && now.top == nil: // the top stays the top
	case same && anew:
		if now.top == nil {
			now.top = old.spot(st.detailScroll)
		}
		st.detailScroll = now.row(*now.top, e)
	}
	now.scroll = st.detailScroll
	st.layout = now
}

// memToTop scrolls to the start of the memory.
func (st *memoriesState) memToTop() { st.detailScroll, st.layout.top = 0, nil }

// matchInView reports whether the active match is among the rows drawn
// last. Only the source shows it.
func (st *memoriesState) matchInView(e memory.Entry) bool {
	if st.activeLine == 0 || !st.layout.raw {
		return false
	}
	row := st.layout.row(memSpot{where: inSource, line: st.activeLine, offset: st.activeCol}, e)
	return row >= st.detailScroll && row < st.detailScroll+st.layout.h
}
