package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/juanrubio/trailmark/internal/index"
)

// marksMsg delivers the marked text of one loaded window.
type marksMsg struct {
	t        *transcriptState
	query    string
	from, to int
	marked   map[int]string
	err      error
}

// markCmd asks for the marked text of the loaded matches, once per
// window. It runs off the UI loop: a window can hold megabytes.
func (m *appModel) markCmd() tea.Cmd {
	t := m.transcript
	if t == nil || m.deps.marks == nil || len(t.matches) == 0 || len(t.msgs) == 0 {
		return nil
	}
	from, to := t.msgs[0].Seq, t.msgs[len(t.msgs)-1].Seq
	if t.markAsked && from >= t.markedFrom && to <= t.markedTo {
		return nil
	}
	t.markedFrom, t.markedTo, t.markAsked, t.marking = from, to, true, true
	msg := marksMsg{t: t, query: t.markQuery, from: from, to: to}
	ctx, marks, path := m.ctx, m.deps.marks, t.row.SourcePath
	return func() tea.Msg {
		msg.marked, msg.err = marks(ctx, path, msg.query, from, to)
		return msg
	}
}

// applyMarks drops results for a transcript, query or window that
// has since been replaced.
func (m *appModel) applyMarks(msg marksMsg) {
	t := m.transcript
	if t != msg.t || t.markQuery != msg.query || t.markedFrom != msg.from || t.markedTo != msg.to {
		return
	}
	t.marking = false
	if msg.err != nil {
		t.status = "Highlighting unavailable for this session."
		return
	}
	// A message whose match is in its marks turns into its source.
	m.keepTranscriptTop(t, func() { t.marked = msg.marked })
	m.revealInMessage(t)
}

// renderSnippet brackets and accents the marked matches, so they read
// without color too.
func renderSnippet(snippet string, style lipgloss.Style) string {
	parts := strings.Split(oneLine(snippet), index.MatchStart)
	out := strings.ReplaceAll(parts[0], index.MatchEnd, "")
	for _, part := range parts[1:] {
		match, rest, _ := strings.Cut(part, index.MatchEnd)
		out += "[" + style.Render(match) + "]" + rest
	}
	return out
}
