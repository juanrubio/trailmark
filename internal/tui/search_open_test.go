package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/index"
)

// metadataOnly is a test model whose content search finds nothing, so
// that results are matches in a session's purpose or directory.
func metadataOnly(t *testing.T) *appModel {
	t.Helper()
	m := testModel(t)
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		return index.ContentResult{}, nil
	}
	return m
}

func typeSearch(m *appModel, query string) {
	send(m, "s")
	for _, r := range query {
		m.Update(key(string(r)))
	}
	send(m, "enter")
}

func TestMetadataMatchOpensWhateverScopeFoundIt(t *testing.T) {
	for _, tc := range []struct {
		name, query, broaden, source string
		narrow                       func(m *appModel)
	}{
		{"older than the window", "Ancient", "a", "/logs/old.jsonl", func(*appModel) {}},
		{"another project", "deployment", "P", "/logs/b.jsonl", func(m *appModel) { m.project = "/home/dev/repos/trailmark" }},
		{"another harness", "deployment", "H", "/logs/b.jsonl", func(m *appModel) { m.harness = "codex" }},
		{"hidden by the list filter", "deployment", "", "/logs/b.jsonl", func(m *appModel) { m.filterText = "recent-session" }},
		{"collapsed child", "subtask", "", "/logs/child.jsonl", func(*appModel) {}},
	} {
		for _, width := range []int{120, 80} {
			m := metadataOnly(t)
			m.width = width
			tc.narrow(m)
			m.invalidateCards()
			m.clampSelection()
			window, project, harness, filter, sel := m.windowDays, m.project, m.harness, m.filterText, m.sel

			typeSearch(m, tc.query)
			if tc.broaden != "" {
				send(m, tc.broaden)
			}
			send(m, "enter")
			c, ok := m.selected()
			view := m.View().Content
			if !ok || c.row.SourcePath != tc.source || !strings.Contains(view, "Matched in Purpose") || strings.Contains(view, "Search session content") {
				t.Errorf("%s at %d: overview not shown, selected %q:\n%s", tc.name, width, c.row.SourcePath, view)
				continue
			}
			send(m, "esc")
			if view := m.View().Content; m.search == nil || !strings.Contains(view, "Metadata match in Purpose") {
				t.Errorf("%s at %d: Esc did not return to the results:\n%s", tc.name, width, view)
				continue
			}
			send(m, "esc")
			if m.search != nil || m.windowDays != window || m.project != project || m.harness != harness || m.filterText != filter || m.sel != sel || m.overviewOpen || m.focus != focusList {
				t.Errorf("%s at %d: home not restored: %d %q %q %q sel %d, overview %v", tc.name, width, m.windowDays, m.project, m.harness, m.filterText, m.sel, m.overviewOpen)
			}
		}
	}
}

func TestOverviewOverResultsKeepsThem(t *testing.T) {
	m := metadataOnly(t)
	m.width = 80
	send(m, "enter") // search started from an open overview
	typeSearch(m, "deployment")
	send(m, "enter")
	for _, leave := range []string{"q", "s"} {
		send(m, leave)
		if m.search == nil || !strings.Contains(m.View().Content, "Metadata match in Purpose") {
			t.Fatalf("%s did not return to the results", leave)
		}
		send(m, "enter")
	}
	// Widening the terminal keeps the overview up.
	m.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
	if view := m.View().Content; !strings.Contains(view, "Matched in Purpose") || strings.Contains(view, "Search session content") {
		t.Errorf("resize left the overview:\n%s", view)
	}
	// A transcript opened from it returns to it.
	send(m, "t")
	if m.transcript == nil {
		t.Fatal("no transcript")
	}
	send(m, "esc")
	if view := m.View().Content; m.transcript != nil || !strings.Contains(view, "Matched in Purpose") {
		t.Errorf("Esc from the transcript:\n%s", view)
	}
	send(m, "esc")
	send(m, "esc")
	// Now wide, the overview it started from is the focused side pane.
	if m.search != nil || m.focus != focusOverview || m.overviewOpen {
		t.Errorf("the overview search started from was not restored")
	}
}

func selectedPath(m *appModel) string {
	c, _ := m.selected()
	return c.row.SourcePath
}

func TestLeavingResultsRestoresTheSelectedSession(t *testing.T) {
	// A child's parent is expanded to show it, below the selection here.
	m := metadataOnly(t)
	for i, c := range m.cards() {
		if c.row.SourcePath == "/logs/orphan.jsonl" {
			m.sel = i
		}
	}
	m.refreshDetail()
	typeSearch(m, "subtask")
	send(m, "enter")
	send(m, "esc")
	send(m, "esc")
	if got := selectedPath(m); got != "/logs/orphan.jsonl" || m.expanded["/logs/parent.jsonl"] {
		t.Errorf("after a child's match: selected %q, parent expanded %v", got, m.expanded["/logs/parent.jsonl"])
	}

	// Sessions applied from the overview move the list under it.
	m = metadataOnly(t)
	want := selectedPath(m)
	typeSearch(m, "deployment")
	send(m, "enter")
	newer := fixtureSessions()[0]
	newer.SourcePath, newer.ID, newer.LastActivity = "/logs/new.jsonl", "n1", at(15, 11)
	m.applySessions(append([]index.SessionRow{newer}, fixtureSessions()...))
	send(m, "esc")
	send(m, "esc")
	if got := selectedPath(m); got != want {
		t.Errorf("after new sessions: selected %q, want %q", got, want)
	}
}

func TestResizingAnOverviewOverResultsKeepsFocusVisible(t *testing.T) {
	for _, widths := range [][2]int{{130, 80}, {80, 130}} {
		m := metadataOnly(t)
		m.width = widths[0]
		if m.isWide() {
			send(m, "tab")
		} else {
			send(m, "enter")
		}
		typeSearch(m, "deployment")
		send(m, "enter")
		m.Update(tea.WindowSizeMsg{Width: widths[1], Height: 40})
		send(m, "esc")
		send(m, "esc")
		if m.focus != focusOverview || m.overviewOpen == m.isWide() {
			t.Errorf("%v: focus %v, overview open %v, wide %v", widths, m.focus, m.overviewOpen, m.isWide())
		}
	}
}

// Titles and directories are matched here, message text in the index;
// both must split a query the same way.
func TestQueryTermsSplitAsTheIndexDoes(t *testing.T) {
	for query, want := range map[string][]string{
		"検索\u3000テスト": {"検索", "テスト"},
		`make " " it`: {"make", "it"},
		`a "b  c" d`:  {"a", "b  c", "d"},
	} {
		if got := queryTerms(query); !slices.Equal(got, want) {
			t.Errorf("%q = %q, want %q", query, got, want)
		}
	}
}
