package tui

// showSessionList makes the list active, in place of the overview.
func (m *appModel) showSessionList() {
	m.focus, m.overviewOpen, m.fullScreen = focusList, false, false
}

// endFullScreen returns to two panes with the list active, because the
// session that filled the screen is no longer listed. While a search is
// open its scope is listed instead; closing it checks again.
func (m *appModel) endFullScreen() {
	if m.fullScreen && m.search == nil {
		m.showSessionList()
	}
}

// twoPanesNext reports that Esc leads from the overview to two panes.
func (m *appModel) twoPanesNext() bool { return m.fullScreen && m.isWide() && !m.peeking() }

// memTwoPanesNext reports that Esc leads from the memory to two panes.
func (m *appModel) memTwoPanesNext() bool { return m.mem.fullScreen && m.isWide() }
