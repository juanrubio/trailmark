package tui

import (
	"testing"
)

// peekModel shows the overview of a metadata match over the results.
func peekModel(t *testing.T) *appModel {
	t.Helper()
	m, _ := resultsModel(t)
	send(m, "enter") // the first result is a metadata match
	if !m.peeking() {
		t.Fatal("no overview over the results")
	}
	return m
}

func TestPeekIgnoresKeysThatWouldUnsettleTheResults(t *testing.T) {
	for _, width := range []int{120, 80} {
		for _, k := range []string{"p", "w", "h", "m", ","} {
			m := peekModel(t)
			m.width = width
			scope, groups, sel := m.searchScope(), len(m.search.groups), m.sel
			m.Update(key(k))
			if m.overlay != overlayNone || m.settings != nil || m.memoriesOpen() || !m.peeking() || m.sel != sel {
				t.Errorf("%d %s: opened something or left the overview", width, k)
			}
			send(m, "esc")
			if m.peeking() || m.search == nil || m.searchScope() != scope || len(m.search.groups) != groups {
				t.Errorf("%d %s: esc did not lead back to the same results", width, k)
			}
		}
	}
}

func TestChangedDetailsUnderResultsAndPeek(t *testing.T) {
	for name, model := range map[string]func(*testing.T) *appModel{
		"results": func(t *testing.T) *appModel { m, _ := resultsModel(t); return m },
		"peek":    peekModel,
		// The list filter is set aside while peeking.
		"peek from a filtered list": func(t *testing.T) *appModel {
			m := testModel(t)
			m.filterText = "deployment"
			m.clampSelection()
			typeSearch(m, "investigate")
			send(m, "enter")
			if !m.peeking() {
				t.Fatal("no overview over the results")
			}
			return m
		},
	} {
		m := model(t)
		scope, sel, cursor, groups := m.searchScope(), m.sel, m.search.cursor, len(m.search.groups)
		row, _ := m.selected()
		fresh := fixtureSessions()
		for i := range fresh {
			fresh[i].Partial = true
		}
		m.Update(scanDoneMsg{sessions: fresh})
		got, _ := m.selected()
		if m.hasPending || m.searchScope() != scope || m.sel != sel || got.row.SourcePath != row.row.SourcePath || m.search.cursor != cursor || len(m.search.groups) != groups {
			t.Errorf("%s: pending=%v sel=%d cursor=%d groups=%d", name, m.hasPending, m.sel, m.search.cursor, len(m.search.groups))
		}
		for _, g := range m.search.groups {
			if !g.row.Partial {
				t.Errorf("%s: result row not updated", name)
			}
		}
	}
}

func TestTooSmallSearchAndPeekIgnoreKeys(t *testing.T) {
	results, _ := resultsModel(t)
	for name, m := range map[string]*appModel{"results": results, "peek": peekModel(t)} {
		peeking, cursor, query, scope := m.peeking(), m.search.cursor, m.search.query, m.searchScope()
		m.width, m.height = 39, 30
		for _, k := range []string{"j", "esc", "/", "a", "enter", "s", "e"} {
			if _, cmd := m.Update(key(k)); cmd != nil {
				t.Errorf("%s %q: ran a command", name, k)
			}
		}
		if m.search == nil || m.peeking() != peeking || m.search.cursor != cursor || m.search.query != query || m.search.editing || m.searchScope() != scope {
			t.Errorf("%s: hidden state changed", name)
		}
	}
}

// The scope underneath includes the list filter the peek set aside, so
// a rename that leaves it has to wait.
func TestRenameOutOfTheFilterUnderAPeekStaysPending(t *testing.T) {
	m := testModel(t)
	m.filterText = "deployment"
	m.clampSelection()
	typeSearch(m, "investigate")
	send(m, "enter")
	fresh := fixtureSessions()
	fresh[1].Purpose = "Something else"
	m.Update(scanDoneMsg{sessions: fresh})
	if !m.hasPending {
		t.Error("applied in place although the list underneath would lose a card")
	}
}
