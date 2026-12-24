package tui

import (
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

func overviewModel(t *testing.T, width int) (*appModel, string) {
	t.Helper()
	m := testModel(t)
	m.width = width
	send(m, "j")
	send(m, "enter")
	m.overviewScroll = 2
	m.View()
	c, _ := m.selected()
	return m, c.row.SourcePath
}

func assertInOverview(t *testing.T, m *appModel, what, path string, scroll int) {
	t.Helper()
	c, _ := m.selected()
	m.View()
	if m.focus != focusOverview && !m.overviewOpen || c.row.SourcePath != path || m.overviewScroll != scroll {
		t.Errorf("%s: focus=%v open=%v selected=%s scroll=%d, want %s at %d", what, m.focus, m.overviewOpen, c.row.SourcePath, m.overviewScroll, path, scroll)
	}
}

func TestOverviewKeysWorkAndReturn(t *testing.T) {
	for _, width := range []int{120, 80} {
		for _, k := range []string{"p", "w", "h", ","} {
			for _, close := range []string{"esc", "enter"} {
				m, path := overviewModel(t, width)
				scroll := m.overviewScroll
				send(m, k)
				if m.overlay != overlaySelector && m.settings == nil {
					t.Fatalf("%d %s: nothing opened", width, k)
				}
				// Enter keeps the current choice in a selector.
				if k == "," {
					close = "esc"
				}
				send(m, close)
				assertInOverview(t, m, k+" "+close, path, scroll)
			}
		}
		m, path := overviewModel(t, width)
		scroll := m.overviewScroll
		m.Update(key("m"))
		if !m.memoriesOpen() {
			t.Fatalf("%d m: Memories not opened", width)
		}
		send(m, "m")
		assertInOverview(t, m, "m", path, scroll)
	}
}

func TestOverviewReturnsToListWhenSessionIsNotListed(t *testing.T) {
	for _, width := range []int{120, 80} {
		m, _ := overviewModel(t, width) // a Claude Code session
		send(m, "h")
		send(m, "j") // Codex
		send(m, "enter")
		if m.harness == "" || m.focus != focusList || m.overviewOpen {
			t.Errorf("%d selector: harness=%q focus=%v open=%v", width, m.harness, m.focus, m.overviewOpen)
		}

		m, path := overviewModel(t, width)
		send(m, ",")
		var rest []index.SessionRow
		for _, row := range m.sessions {
			if row.SourcePath != path {
				rest = append(rest, row)
			}
		}
		m.Update(scanDoneMsg{sessions: rest})
		send(m, "esc")
		if m.focus != focusList || m.overviewOpen {
			t.Errorf("%d removed: focus=%v open=%v", width, m.focus, m.overviewOpen)
		}
	}
}

func TestTranscriptHelpReturnsToTheSamePlace(t *testing.T) {
	m := testModel(t)
	send(m, "t")
	send(m, "j")
	cursor := m.transcript.cursor
	send(m, "?")
	if !strings.Contains(m.View().Content, "Keys") {
		t.Fatal("help not shown")
	}
	send(m, "esc")
	if m.transcript == nil || m.transcript.cursor != cursor {
		t.Error("transcript place lost")
	}
}
