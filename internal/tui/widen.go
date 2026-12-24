package tui

import "strings"

// filterElsewhere counts what the filter would show with project,
// harness, and time all widened, when the current scope shows nothing.
func (m *appModel) filterElsewhere() int {
	if m.filterText == "" || len(m.visibleSessions()) > 0 {
		return 0
	}
	n := 0
	for _, s := range m.sessions {
		if matchesText(s, m.filterText) {
			n++
		}
	}
	return n
}

// widenScope drops the project, harness, and time filters and keeps the
// text. It counts as an explicit choice of each.
func (m *appModel) widenScope() {
	m.project, m.harness, m.windowDays = "", "", 0
	m.manualProject, m.manualWindow = true, true
	m.filterSelPrev = 0
	m.sel = 0
	m.overviewScroll = 0
	m.clampSelection()
	m.refreshDetail()
}

func widenOffer(n int) string {
	if n == 1 {
		return "1 session matches outside this scope. Tab shows it."
	}
	return itoa(n) + " sessions match outside this scope. Tab shows all " + itoa(n) + "."
}

// filterEmptyState explains a filter with no results: what Tab would
// reveal, then every active filter.
func (m *appModel) filterEmptyState(w int) string {
	n := m.filterElsewhere()
	lines := []string{"No sessions match the filter here."}
	if n > 0 {
		lines = append(lines, widenOffer(n))
	} else {
		lines[0] = "No sessions match the filter anywhere."
	}
	lines = append(lines, "",
		"Filter: "+oneLine(m.filterText),
		"Project: "+m.projectLabel(),
		"Harness: "+m.harnessLabel(),
		"When: "+m.windowLabel(),
		"", "Press / to edit the filter.")
	var out []string
	for _, line := range lines {
		out = append(out, wrap(line, w)...)
	}
	return strings.Join(out, "\n")
}
