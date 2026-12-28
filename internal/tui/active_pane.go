package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// overviewActive reports whether keys go to the overview beside the
// session list.
func (m *appModel) overviewActive() bool {
	return m.isWide() && m.focus == focusOverview
}

// memDetailActive is overviewActive for the memory beside its list.
func (m *appModel) memDetailActive() bool {
	return m.isWide() && m.mem.focus == memFocusDetail
}

// paneRule is the rule under the header of a two-pane layout. It names
// both panes and shows which one takes the keys: its side is heavy,
// bold and in the accent color.
func (m *appModel) paneRule(w int, left, right string, rightActive bool) string {
	joint := "┬"
	if m.ascii {
		joint = "+"
	}
	listW, _ := memSplit(w)
	at := listW + 1 // the divider's column, see viewMain
	return m.paneTitle(left, at, !rightActive) + m.styles().rule.Render(joint) + m.paneTitle(right, w-at-1, rightActive)
}

// paneTitle is one pane's part of the rule, w cells wide.
func (m *appModel) paneTitle(title string, w int, active bool) string {
	st := m.styles()
	line, lineStyle, titleStyle := m.horizontalRule(), st.rule, st.muted
	if active {
		line, lineStyle, titleStyle = "━", st.accent.Bold(true), st.accent.Bold(true)
		if m.ascii {
			line = "="
		}
	}
	title = " " + title + " "
	rest := max(0, w-2-lipgloss.Width(title))
	return lineStyle.Render(line+line) + titleStyle.Render(title) + lineStyle.Render(strings.Repeat(line, rest))
}

// paintCard adds the marker column and the surface to the rows of a
// card, w cells wide. The selected card is quieter while the pane
// beside the list is active: still marked, but not where keys go.
func (m *appModel) paintCard(rows []string, selected, paneActive bool, w int) []string {
	st := m.styles()
	painted := make([]string, len(rows))
	for i, row := range rows {
		switch {
		case selected && paneActive:
			row = st.raised.Width(w).Render(st.muted.Render(m.quietMarker()) + row)
			if !m.noColor {
				row = m.restoreSurface(row, m.palette().raised)
			}
		case selected:
			row = m.paintBackground(st.selected.Width(w).Render(st.accent.Render(m.selectionMarker())+row), true)
		default:
			row = st.base.Width(w).Render("  " + row)
		}
		painted[i] = row
	}
	return painted
}

func (m *appModel) quietMarker() string {
	if m.ascii {
		return ": "
	}
	return "│ "
}
