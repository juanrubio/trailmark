package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/markdown"
)

// proseWidth is the longest line of prose that is comfortable to read.
const proseWidth = 100

// keepMarks reports that Markdown is shown with its marks. Without
// colors, styles alone cannot carry the difference.
func (m *appModel) keepMarks() bool { return m.noColor || m.ascii }

// ink is what a terminal needs before and after a text in some style.
type ink struct{ on, off string }

func newInk(style lipgloss.Style) ink {
	on, off, _ := strings.Cut(style.Render("x"), "x")
	return ink{on, off}
}

// ink returns the codes for a style in the current theme.
func (m *appModel) ink(s markdown.Style) ink {
	st := m.styles()
	if m.inks == nil || m.inkTheme != m.theme {
		m.inks, m.inkTheme = map[markdown.Style]ink{}, m.theme
	}
	if codes, ok := m.inks[s]; ok {
		return codes
	}
	codes := newInk(m.markdownStyle(st, s))
	m.inks[s] = codes
	return codes
}

func (m *appModel) markdownStyle(st themeStyles, s markdown.Style) lipgloss.Style {
	has := func(bit markdown.Style) bool { return s&bit != 0 }
	if has(markdown.Match) {
		return st.match
	}
	style := lipgloss.NewStyle()
	switch {
	case has(markdown.Muted):
		style = st.muted
	case has(markdown.Accent):
		style = st.accent
	case has(markdown.Link | markdown.Code):
		style = st.path
	}
	if has(markdown.Code|markdown.Block) && !m.noColor {
		style = style.Background(lipgloss.Color(m.palette().raised))
	}
	return style.Bold(has(markdown.Bold)).Italic(has(markdown.Italic)).Strikethrough(has(markdown.Strike))
}

// paintLine draws a row of formatted text.
func (m *appModel) paintLine(line markdown.Line) string {
	var b strings.Builder
	for _, s := range line.Spans {
		codes := m.ink(s.Style)
		if s.URL != "" {
			b.WriteString(ansi.SetHyperlink(s.URL))
		}
		b.WriteString(codes.on)
		b.WriteString(s.Text)
		b.WriteString(codes.off)
		if s.URL != "" {
			b.WriteString(ansi.ResetHyperlink())
		}
	}
	return b.String()
}

// formatMessage formats a text of a session. What was typed keeps its
// marks: it is often not meant as Markdown.
func (m *appModel) formatMessage(text string, w int, typed bool) *markdown.Layout {
	return markdown.Format(text, markdown.Options{Width: w, Prose: proseWidth, Keep: typed || m.keepMarks()})
}

// notFormatted is a note for the heading of a text that is shown as its
// source, or "".
func notFormatted(l *markdown.Layout) string {
	if why := whySource(l); why != "" {
		return " · Not formatted: " + why
	}
	return ""
}

// switchLabel names what v changes to.
func switchLabel(source bool) string {
	if source {
		return "Formatted"
	}
	return "Source"
}

// whySource says why a text is shown as its source although it should be
// formatted, or "".
func whySource(l *markdown.Layout) string {
	switch l.Reason {
	case markdown.TooLarge:
		return "it is larger than 256 KiB"
	case markdown.TooSlow:
		return "that would take too long"
	case markdown.Incomplete:
		return "that would hide some of it"
	}
	return ""
}
