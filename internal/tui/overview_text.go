package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/juanrubio/trailmark/internal/markdown"
)

// The texts of a session that the overview shows.
const (
	initialRequest = iota
	latestUser
	latestReply
	overviewTextCount
)

// overviewTextFrom is what the layout of a text depends on.
type overviewTextFrom struct {
	text                string
	w                   int
	typed, keep, source bool
}

// overviewText is one of those texts, laid out but not painted.
type overviewText struct {
	from overviewTextFrom
	body *markdown.Layout
	rows []string // what each row shows

	// The text as it reads, for finding: worked out when it is needed.
	read     string
	segments []findSegment
}

// overviewText lays out a text of the selected session, once.
func (m *appModel) overviewText(which int, text string, w int) *overviewText {
	from := overviewTextFrom{text: text, w: w, typed: which != latestReply, keep: m.keepMarks(), source: m.showSource}
	if t := m.overviewTexts[which]; t != nil && t.from == from {
		return t
	}
	t := &overviewText{from: from}
	if clean := sanitizeText(text); from.source {
		t.body = markdown.Source(clean, w)
	} else {
		t.body = m.formatMessage(clean, w, from.typed)
	}
	for _, line := range t.body.Lines {
		t.rows = append(t.rows, line.Text())
	}
	m.overviewTexts[which] = t
	return t
}

// findable is the text as it reads, and where each part of it is shown.
func (t *overviewText) findable() (string, []findSegment) {
	if t.segments == nil {
		var read strings.Builder
		at := 0
		for _, p := range t.body.Read() {
			read.WriteString(p.Before)
			read.WriteString(p.Text)
			at += utf8.RuneCountInString(p.Before)
			n := utf8.RuneCountInString(p.Text)
			t.segments = append(t.segments, findSegment{line: p.Row, offset: at, length: n, prefix: p.Col})
			at += n
		}
		t.read = read.String()
	}
	return t.read, t.segments
}

// placedText is where the overview shows a text.
type placedText struct {
	*overviewText
	which, start int
}

// paintOverview draws the lines from..to, which until then hold what
// the texts show without their styles.
func (m *appModel) paintOverview(lines []string, from, to int) {
	for _, t := range m.overviewPlaced {
		for i := max(from, t.start); i < min(to, t.start+len(t.rows)); i++ {
			lines[i] = m.paintLine(t.body.Row(i - t.start))
		}
	}
}

// toggleSource switches the overview and the transcript between
// formatted text and its source. The text at the top of the overview
// stays there.
func (m *appModel) toggleSource() {
	m.normalizeOverviewScroll()
	before, top := m.overviewPlaced, m.overviewScroll
	m.showSource = !m.showSource
	m.normalizeOverviewScroll()
	for i := len(before) - 1; i >= 0; i-- {
		old := before[i]
		if top < old.start || i >= len(m.overviewPlaced) {
			continue
		}
		t, row := m.overviewPlaced[i], top-old.start
		if row < len(old.rows) {
			m.overviewScroll = t.start + t.body.RowAt(old.body.OffsetAt(row))
		} else { // below the text
			m.overviewScroll = t.start + len(t.rows) + row - len(old.rows)
		}
		m.normalizeOverviewScroll()
		return
	}
}
