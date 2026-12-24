package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/index"
)

type searchCall struct{ ctx context.Context }

// searchModel is a test model in search mode with a typed query,
// whose content search records each call.
func searchModel(t *testing.T) (*appModel, *[]searchCall) {
	t.Helper()
	m := testModel(t)
	calls := &[]searchCall{}
	m.deps.content = func(ctx context.Context, _ string, _ []string, _ int) (index.ContentResult, error) {
		*calls = append(*calls, searchCall{ctx})
		row := fixtureSessions()[0]
		return index.ContentResult{Groups: []index.ContentGroup{{Row: row, Count: len(*calls), Hits: []index.SearchHit{{SourcePath: row.SourcePath, Seq: 1, Kind: "message", Snippet: "[zzz]"}}}}}, nil
	}
	send(m, "s")
	for _, r := range "zzz" {
		m.Update(key(string(r)))
	}
	return m, calls
}

func press(m *appModel, s string) tea.Cmd {
	_, cmd := m.Update(key(s))
	return cmd
}

func TestContentSearchRunsOutsideTheUpdateLoop(t *testing.T) {
	m, calls := searchModel(t)
	cmd := press(m, "enter")
	if len(*calls) != 0 || cmd == nil {
		t.Fatalf("search must be deferred to a command: %d calls, cmd nil %v", len(*calls), cmd == nil)
	}
	view := m.View().Content
	if !strings.Contains(view, "Searching…") || strings.Contains(view, "No matches") {
		t.Errorf("running search must say so and not report no matches:\n%s", view)
	}
	m.Update(cmd())
	view = m.View().Content
	if strings.Contains(view, "Searching…") || !strings.Contains(view, "1 match") || strings.Contains(view, "1 matches") {
		t.Errorf("results not shown:\n%s", view)
	}
}

func TestBroadeningDropsTheStaleSearch(t *testing.T) {
	for _, broaden := range []string{"a", "P", "H"} {
		m, calls := searchModel(t)
		first := press(m, "enter")
		second := press(m, broaden)
		if first == nil || second == nil {
			t.Fatalf("%s: search must run as a command", broaden)
		}
		stale := first()
		if (*calls)[0].ctx.Err() == nil {
			t.Errorf("%s: the replaced search was not cancelled", broaden)
		}
		m.Update(stale)
		if len(m.search.groups) != 0 || !strings.Contains(m.View().Content, "Searching…") {
			t.Errorf("%s: stale result was applied", broaden)
		}
		m.Update(second())
		m.Update(stale) // arriving late must not replace newer results
		if len(m.search.groups) == 0 || m.search.groups[0].count != 2 {
			t.Errorf("%s: groups = %+v", broaden, m.search.groups)
		}
	}
}

func TestEscCancelsARunningSearch(t *testing.T) {
	m, calls := searchModel(t)
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("search must run as a command")
	}
	press(m, "esc")
	if m.search != nil {
		t.Fatal("Esc must leave search")
	}
	late := cmd()
	if (*calls)[0].ctx.Err() == nil {
		t.Error("Esc did not cancel the search")
	}
	m.Update(late)
	if m.search != nil {
		t.Error("a late result must not reopen search")
	}
	send(m, "s") // a new search must ignore the old result too
	m.Update(late)
	if len(m.search.groups) != 0 || m.search.ran {
		t.Error("a new search accepted an old result")
	}
}

func TestEditingTheQueryCancelsARunningSearch(t *testing.T) {
	m, calls := searchModel(t)
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("search must run as a command")
	}
	press(m, "/")
	late := cmd()
	if (*calls)[0].ctx.Err() == nil {
		t.Error("editing did not cancel the search")
	}
	m.Update(late)
	if len(m.search.groups) != 0 || strings.Contains(m.View().Content, "Searching…") {
		t.Error("cancelled search still shown while editing")
	}
}

func TestSearchResultsOmitSessionsRemovedMeanwhile(t *testing.T) {
	m, _ := searchModel(t)
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("search must run as a command")
	}
	msg := cmd()
	m.Update(scanDoneMsg{sessions: fixtureSessions()[1:]})
	m.Update(msg)
	if len(m.search.groups) != 0 {
		t.Errorf("removed session still listed: %+v", m.search.groups)
	}
}
