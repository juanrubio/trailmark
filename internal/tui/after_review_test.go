package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFilterEscLeavesParentsAsTheyWere(t *testing.T) {
	m := testModel(t)
	// The parent falls outside the window, so its child is listed alone.
	for i := range m.sessions {
		if m.sessions[i].SourcePath == "/logs/parent.jsonl" {
			m.sessions[i].LastActivity = at(1, 9)
		}
	}
	m.invalidateCards()
	for i, c := range m.cards() {
		if c.row.SourcePath == "/logs/child.jsonl" {
			m.sel = i
		}
	}
	if selectedPath(m) != "/logs/child.jsonl" {
		t.Fatal("setup: child not listed")
	}
	send(m, "/")
	send(m, "esc")
	if m.expanded["/logs/parent.jsonl"] || selectedPath(m) != "/logs/child.jsonl" {
		t.Errorf("expanded %v, selected %q", m.expanded["/logs/parent.jsonl"], selectedPath(m))
	}
}

func TestSettingsSaysTheCacheIsStillClearing(t *testing.T) {
	m := testModel(t)
	m.deps.settings = &clearingSettings{}
	m.width, m.height = 80, 24
	cmd := confirmClear(t, m)
	if cmd == nil {
		t.Fatal("clear not started")
	}
	send(m, "esc")
	send(m, ",")
	send(m, "a")
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Clearing the cache…") {
		t.Errorf("reopened settings are silent:\n%s", view)
	}
	m.Update(cmd())
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "Clearing the cache…") {
		t.Errorf("still shown after the clear:\n%s", view)
	}
}
