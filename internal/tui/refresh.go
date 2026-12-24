package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/index"
)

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

// takeScanned applies changed details in place when no card would
// appear, disappear or move; anything else waits as new activity.
func (m *appModel) takeScanned(fresh []index.SessionRow) {
	if sessionsSignature(fresh) == sessionsSignature(m.sessions) {
		if slices.EqualFunc(m.sessions, fresh, sameRow) {
			m.pending, m.hasPending = nil, false
			return
		}
		if list, ok := m.keepsCards(fresh); ok {
			m.applyDetails(fresh, list)
			m.pending, m.hasPending = nil, false
			return
		}
	}
	m.pending, m.hasPending = fresh, true
}

// sameRow compares every field, the time by value.
func sameRow(a, b index.SessionRow) bool {
	at, bt := a.LastActivity, b.LastActivity
	a.LastActivity, b.LastActivity = nil, nil
	if at == nil || bt == nil {
		return a == b && at == bt
	}
	return a == b && at.Equal(*bt)
}

// keepsCards reports whether the list would hold the same cards in the
// same places with the fresh rows, both as shown and, during a content
// search, in the scope that closing it returns to. It also returns the
// list built for the shown scope, so that it is not built twice.
func (m *appModel) keepsCards(fresh []index.SessionRow) (listCache, bool) {
	same := func(scope appModel) (listCache, bool) {
		before := scope.cards()
		scope.sessions, scope.cache = fresh, listCache{}
		if len(before) == 0 {
			scope.chooseAutomaticWindow() // an empty list may widen
		}
		after := scope.cards()
		return scope.cache, slices.EqualFunc(before, after, func(a, b card) bool {
			return a.row.SourcePath == b.row.SourcePath && a.child == b.child && a.childCount == b.childCount
		})
	}
	list, ok := same(*m)
	if ok && m.search != nil {
		home := *m
		home.windowDays, home.project, home.harness = m.search.savedWindow, m.search.savedProject, m.search.savedHarness
		home.filterText, home.cache = m.search.savedFilter, listCache{}
		home.manualWindow = m.search.savedManual
		if m.search.peeking {
			home.expanded = m.search.peekExpanded
		}
		_, ok = same(home)
	}
	return list, ok
}

// applyDetails replaces the rows, including the copies open views hold.
func (m *appModel) applyDetails(fresh []index.SessionRow, list listCache) {
	m.sessions, m.cache = fresh, list
	m.partialCount = countPartial(fresh)
	if m.transcript == nil && m.search == nil {
		return
	}
	rows := make(map[string]index.SessionRow, len(fresh))
	for _, row := range fresh {
		rows[row.SourcePath] = row
	}
	if m.transcript != nil {
		if row, ok := rows[m.transcript.row.SourcePath]; ok {
			m.transcript.row = row
		}
	}
	if m.search != nil {
		for i, group := range m.search.groups {
			if row, ok := rows[group.row.SourcePath]; ok {
				m.search.groups[i].row = row
			}
		}
	}
}
