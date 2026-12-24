package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestLeavingResultsKeepsThePlaceInTheOverview(t *testing.T) {
	m := metadataOnly(t)
	m.width, m.height = 80, 14
	send(m, "enter")
	send(m, "e")
	send(m, "/")
	m.Update(key("w"))
	send(m, "enter")
	send(m, "j")
	send(m, "j")
	m.View()
	scroll, find, expanded := m.overviewScroll, m.overviewFind, m.workExpanded
	if scroll == 0 || find.query == "" || !expanded {
		t.Fatalf("setup: scroll %d, find %q, expanded %v", scroll, find.query, expanded)
	}
	typeSearch(m, "deployment")
	send(m, "enter")
	send(m, "esc")
	send(m, "esc")
	m.View()
	if m.overviewScroll != scroll || m.overviewFind.query != find.query || m.overviewFind.current != find.current || m.workExpanded != expanded {
		t.Errorf("scroll %d (want %d), find %q, expanded %v", m.overviewScroll, scroll, m.overviewFind.query, m.workExpanded)
	}
}

func TestResultsSayWhyTheOverviewClosed(t *testing.T) {
	m := metadataOnly(t)
	m.width = 80
	typeSearch(m, "deployment")
	send(m, "enter")
	// The reason must not push the key hints off a short terminal.
	m.height = 14
	var rest []index.SessionRow
	for _, s := range fixtureSessions() {
		if s.SourcePath != "/logs/b.jsonl" {
			rest = append(rest, s)
		}
	}
	m.removeAbsentSessions(rest)
	view := strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
	if m.search == nil || m.peeking() || !strings.Contains(view, "The selected session is no longer included.") || strings.Contains(view, "nearest remaining") {
		t.Errorf("no explanation on the results:\n%s", view)
	}
	for _, hint := range []string{"Select", "Edit query", "All time", "Esc Back"} {
		if !strings.Contains(view, hint) {
			t.Errorf("key hint %q pushed off:\n%s", hint, view)
		}
	}
}

func TestSearchCountAgreesWithTheList(t *testing.T) {
	m := testModel(t)
	rows := fixtureSessions()
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		hit := []index.SearchHit{{SourcePath: rows[0].SourcePath, Seq: 1, Kind: "message", Snippet: "a"}}
		return index.ContentResult{
			Groups: []index.ContentGroup{{Row: rows[0], Count: 1, Hits: hit}},
			Cut:    []string{rows[2].SourcePath},
		}, nil
	}
	typeSearch(m, "deployment") // one more session holds it in its purpose
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Showing 2 of 3 sessions") {
		t.Errorf("count:\n%s", view)
	}
	// A session the limit cut, gone by now, is no longer counted.
	m.removeAbsentSessions(append(rows[:2:2], rows[3:]...))
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "of 3 sessions") {
		t.Errorf("counts a removed session:\n%s", view)
	}
}
