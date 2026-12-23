package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTabSwitchesListAndOverviewFocus(t *testing.T) {
	for _, press := range []tea.KeyPressMsg{{Code: tea.KeyTab}, {Code: tea.KeyTab, Mod: tea.ModShift}} {
		m := testModel(t)
		m.Update(press)
		if m.focus != focusOverview || m.overviewOpen {
			t.Fatalf("%s from the list: focus=%v open=%v", press, m.focus, m.overviewOpen)
		}
		m.Update(press)
		if m.focus != focusList || m.overviewOpen {
			t.Fatalf("%s from the overview: focus=%v open=%v", press, m.focus, m.overviewOpen)
		}
		// One pane at a time: Tab neither opens nor closes it.
		m.width = 80
		m.Update(press)
		if m.focus != focusList || m.overviewOpen {
			t.Fatalf("narrow %s from the list: focus=%v open=%v", press, m.focus, m.overviewOpen)
		}
		send(m, "enter")
		m.Update(press)
		if !m.overviewOpen {
			t.Fatalf("narrow %s closed the overview", press)
		}
	}
}

func TestHelpDocumentsTab(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 80, 60
	send(m, "?")
	view := m.View().Content
	sessions, _, _ := strings.Cut(view, "Memories:")
	if !strings.Contains(sessions, "Tab          Switch panes (wide only)") {
		t.Errorf("help does not describe Tab for sessions:\n%s", view)
	}
}
