package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

// resultsModel shows one content hit and one metadata match, and
// records the scope of each search.
func resultsModel(t *testing.T) (*appModel, *[]int) {
	t.Helper()
	m := testModel(t)
	sizes := &[]int{}
	m.deps.content = func(_ context.Context, _ string, paths []string, _ int) (index.ContentResult, error) {
		*sizes = append(*sizes, len(paths))
		row := fixtureSessions()[0]
		hit := index.SearchHit{SourcePath: row.SourcePath, Seq: 2, Kind: "message", Snippet: "a passage"}
		return index.ContentResult{Groups: []index.ContentGroup{{Row: row, Count: 1, Hits: []index.SearchHit{hit}}}}, nil
	}
	typeSearch(m, "deployment") // also the purpose of another session
	return m, sizes
}

func TestSearchResultsScopeKeys(t *testing.T) {
	for _, tc := range []struct {
		key   string
		moves []string // in the selector, from the current choice
		label string
	}{
		{"w", []string{"down", "down"}, "All time"},
		{"h", []string{"down"}, "Codex"},
	} {
		m, sizes := resultsModel(t)
		window, harness := m.search.savedWindow, m.search.savedHarness
		send(m, tc.key)
		if m.overlay != overlaySelector {
			t.Fatalf("%s opened no selector", tc.key)
		}
		for _, move := range tc.moves {
			send(m, move)
		}
		if _, cmd := m.Update(key("enter")); cmd != nil {
			m.Update(cmd())
		}
		view := ansi.Strip(m.View().Content)
		if len(*sizes) != 2 || !strings.Contains(view, "Search session content") || !strings.Contains(view, tc.label) {
			t.Errorf("%s: %d searches:\n%s", tc.key, len(*sizes), view)
		}
		// Closing without a change does not search again.
		send(m, tc.key)
		send(m, "esc")
		if len(*sizes) != 2 || m.search == nil {
			t.Errorf("%s then Esc: %d searches", tc.key, len(*sizes))
		}
		send(m, "esc")
		if m.windowDays != window || m.harness != harness || m.manualWindow {
			t.Errorf("%s: home scope not restored: %d %q manual %v", tc.key, m.windowDays, m.harness, m.manualWindow)
		}
	}
}

func TestSearchResultsEditHelpAndCopy(t *testing.T) {
	m, _ := resultsModel(t)

	// The metadata match comes first and has no passage.
	send(m, "c")
	if m.overlay != overlayNone || !strings.Contains(ansi.Strip(m.View().Content), "no passage to copy") {
		t.Errorf("c on a metadata match:\n%s", ansi.Strip(m.View().Content))
	}
	send(m, "j")
	if strings.Contains(m.View().Content, "no passage to copy") {
		t.Error("the reason stays after moving on")
	}
	send(m, "c")
	if m.overlay != overlayCopyPreview || !strings.Contains(m.copyPreview.text, "Source: /logs/a.jsonl") || !strings.Contains(m.copyPreview.text, "line ") {
		t.Fatalf("no preview with source: overlay %v %+v", m.overlay, m.copyPreview)
	}
	send(m, "esc")
	if m.overlay != overlayNone || m.search == nil || m.search.cursor != 1 {
		t.Fatal("Esc from the preview must return to the result")
	}

	send(m, "?")
	if view := ansi.Strip(m.View().Content); m.overlay != overlayHelp || !strings.Contains(view, "Search results:") {
		t.Errorf("help for the results:\n%s", view)
	}
	send(m, "esc")

	send(m, "s")
	if m.search == nil || !m.search.editing || m.search.query != "deployment" {
		t.Errorf("s does not edit the query: %+v", m.search)
	}
}
