package tui

import tea "charm.land/bubbletea/v2"

// refresh is what R does: apply waiting results, else look for new
// sessions. While a scan is running it only asks for that scan's
// result, so repeated presses never queue more scans.
func (m *appModel) refresh() tea.Cmd {
	m.notice = ""
	if m.hasPending {
		m.applyPending()
		return nil
	}
	if m.scansRunning > 0 {
		m.refreshRequested = true
		return nil
	}
	// An empty index with no saved scope must not parse unasked.
	if store, ok := m.deps.settings.(indexingScopeStore); ok && len(m.sessions) == 0 {
		if _, set := store.IndexingDays(); !set {
			m.chooseIndexingScope = true
			return nil
		}
	}
	cmd := m.rescanCmd(false)
	m.refreshRequested = cmd != nil
	return cmd
}

// finishRefresh applies a requested scan result straight away, unless
// the user has moved somewhere a reordering list would disturb; then
// it stays pending behind the New activity cue.
func (m *appModel) finishRefresh() {
	switch {
	case !m.hasPending:
		if m.notice == "" {
			m.notice = "No new sessions or activity."
		}
	case m.overlay == overlayNone && m.search == nil && m.transcript == nil:
		m.applyPending()
	}
}
