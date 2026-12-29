package tui

import (
	"strings"
	"unicode"

	"github.com/juanrubio/trailmark/internal/memory"
)

// memShown is what the detail pane's scroll and match position refer
// to: one entry with one content.
type memShown struct {
	id, text, raw string
	start, end    int
}

func shownFrom(e memory.Entry) memShown {
	return memShown{id: e.ID, text: e.Text, raw: e.RawText, start: e.StartLine, end: e.EndLine}
}

// syncSelection forgets the scroll and match position when the pane
// no longer shows what they were recorded against. Update calls it
// after every message, so no route that changes the selection has to
// remember to.
func (st *memoriesState) syncSelection() {
	var shown memShown
	if e, ok := st.selectedEntry(); ok {
		shown = shownFrom(e)
	}
	query := ""
	if st.searchActive {
		query = st.committedQuery()
	}
	if shown != st.shown {
		st.memToTop()
	}
	if shown != st.shown || query != st.shownQuery {
		st.activeLine, st.activeCol, st.revealPending = 0, 0, false
		if st.notice == st.matchNotice {
			st.notice = ""
		}
		st.matchNotice = ""
	}
	st.shown, st.shownQuery = shown, query
}

// memPlace is what the user was looking at when a filter or search
// input opened.
type memPlace struct {
	sel                   int
	reading               bool // the detail was active
	shown                 memShown
	shownQuery            string
	scroll                int
	layout                memLayout // which scroll belongs to
	fullScreen            bool
	activeLine, activeCol int
	matchNotice           string
}

// startEditing opens an input. Both work on the list, so it becomes
// active.
func (st *memoriesState) startEditing(input string) {
	st.place = memPlace{
		sel: st.sel, reading: st.detailActive(), shown: st.shown, shownQuery: st.shownQuery,
		scroll: st.detailScroll, layout: st.layout, fullScreen: st.fullScreen, activeLine: st.activeLine, activeCol: st.activeCol,
	}
	if st.notice == st.matchNotice {
		st.place.matchNotice = st.matchNotice
	}
	st.editing = input
	st.showList()
}

// returnToMemory goes back to where startEditing was called. If that
// memory has changed since, syncSelection drops the scroll and match
// position again; if it is gone, the list stays active.
func (m *appModel) returnToMemory() {
	st, place := m.mem, m.mem.place
	if !st.selectEntryByID(place.shown.id) {
		st.sel = place.sel
		st.clampSel()
		if _, ok := st.selectedEntry(); ok && place.shown.id != "" {
			st.notice = memoryGone
		}
		return
	}
	st.shown, st.shownQuery = place.shown, place.shownQuery
	st.detailScroll, st.layout = place.scroll, place.layout
	st.activeLine, st.activeCol = place.activeLine, place.activeCol
	if st.notice == "" || st.notice == st.matchNotice {
		st.notice, st.matchNotice = place.matchNotice, place.matchNotice
	}
	if place.reading {
		st.focus, st.fullScreen = memFocusDetail, place.fullScreen
		st.detailOpen = st.fullScreen || !m.isWide()
	}
}

// matchStop is one place n and N move to: a wrapped row of the raw
// view on which a match starts.
type matchStop struct {
	line, col int // source line and rune offset of the row's first match
	row       int // index into the wrapped raw lines
}

// matchStops lays the matching source lines out at width w. A long
// line can hold matches on several rows, and each is a stop.
func (m *appModel) matchStops(e memory.Entry, lines []int, w int) []matchStop {
	wrapped := m.memWrappedRaw(e, w)
	needle := []rune(strings.Map(unicode.ToLower, strings.ReplaceAll(sanitizeText(strings.TrimSpace(m.mem.searchQuery)), "\t", "    ")))
	var stops []matchStop
	row := 0
	for _, line := range lines {
		for row < len(wrapped) && wrapped[row].src < line {
			row++
		}
		first := row
		var text []rune
		var ends []int // rune offset at which each row of the line ends
		for ; row < len(wrapped) && wrapped[row].src == line; row++ {
			text = append(text, []rune(wrapped[row].part)...)
			ends = append(ends, len(text))
		}
		if len(ends) == 0 {
			continue
		}
		lowered := []rune(strings.Map(unicode.ToLower, string(text)))
		found, part := false, 0
		for at := 0; len(needle) > 0 && at+len(needle) <= len(lowered); at++ {
			if string(lowered[at:at+len(needle)]) != string(needle) {
				continue
			}
			for at >= ends[part] {
				part++
			}
			if !found || stops[len(stops)-1].row != first+part {
				stops = append(stops, matchStop{line: line, col: at, row: first + part})
				found = true
			}
			at += len(needle) - 1
		}
		if !found {
			// The match is in text that is not displayed as written.
			stops = append(stops, matchStop{line: line, row: first})
		}
	}
	return stops
}

// currentStop is the index of the stop at or before the active match,
// which stays meaningful when a resize has rewrapped the line.
func (st *memoriesState) currentStop(stops []matchStop) int {
	current := 0
	for i, s := range stops {
		if s.line < st.activeLine || (s.line == st.activeLine && s.col <= st.activeCol) {
			current = i
		}
	}
	return current
}
