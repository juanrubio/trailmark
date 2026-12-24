package tui

import (
	"strings"
	"unicode"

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
	t.marked = msg.marked
	m.revealInMessage(t)
}

// renderSnippet brackets and accents the matches SQLite marked, so
// they read without color too.
func renderSnippet(snippet string, style lipgloss.Style) string {
	parts := strings.Split(oneLine(snippet), index.MatchStart)
	out := strings.ReplaceAll(parts[0], index.MatchEnd, "")
	for _, part := range parts[1:] {
		match, rest, _ := strings.Cut(part, index.MatchEnd)
		out += "[" + style.Render(match) + "]" + rest
	}
	return out
}

// markLines accents the matches of a marked message in its wrapped
// lines. Wrapping only changes whitespace, so the two are aligned by
// counting the other characters, which keeps phrases that wrap and
// long tokens that are split.
func markLines(lines []string, marked string, style lipgloss.Style) []string {
	var matched []bool // one per non-space rune
	inside := false
	for _, r := range sanitizeText(marked) {
		switch {
		case string(r) == index.MatchStart:
			inside = true
		case string(r) == index.MatchEnd:
			inside = false
		case !unicode.IsSpace(r):
			matched = append(matched, inside)
		}
	}
	at := 0
	out := make([]string, len(lines))
	for i, line := range lines {
		var b, run, gap strings.Builder
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(style.Render(run.String()))
				run.Reset()
			}
			b.WriteString(gap.String())
			gap.Reset()
		}
		for _, r := range line {
			if unicode.IsSpace(r) {
				gap.WriteRune(r)
				continue
			}
			hit := at < len(matched) && matched[at]
			at++
			switch {
			case !hit:
				flush()
				b.WriteRune(r)
			default:
				if run.Len() == 0 {
					b.WriteString(gap.String())
				} else {
					run.WriteString(gap.String())
				}
				gap.Reset()
				run.WriteRune(r)
			}
		}
		flush()
		out[i] = b.String()
	}
	return out
}
