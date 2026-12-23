package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestMemoriesSnippetShowsALateMatch(t *testing.T) {
	lines := map[string]string{
		"short line":   "needleword at the start",
		"late match":   strings.Repeat("fictional ", 9) + "needleword and a tail that goes on " + strings.Repeat("further ", 9),
		"match at end": strings.Repeat("fictional ", 12) + "needleword",
		"very late":    strings.Repeat("fictional ", 200) + "needleword tail",
		"wide before":  strings.Repeat("架構說明", 20) + "needleword" + strings.Repeat("架構說明", 20),
		"odd wide":     "a" + strings.Repeat("架", 90) + "needleword",
	}
	for name, line := range lines {
		for _, width := range []int{40, 80, 120, 160} {
			m, loader := memTestModel(t)
			loader.cat = &memory.Catalog{Sources: []memory.SourceStatus{{State: "ok"}}, Entries: []memory.Entry{{
				ID: "e-late", DocumentID: "d-late", Path: "/fake/memory/late.md",
				Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
				Title: "Late match", StartLine: 1, EndLine: 1, Text: line, RawText: line,
			}}}
			m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
			openMemoriesForTest(t, m)
			send(m, "s")
			typeText(m, "needleword")
			send(m, "enter")
			found := false
			for _, row := range strings.Split(ansi.Strip(m.View().Content), "\n") {
				list, _, _ := strings.Cut(row, "│") // list pane only
				found = found || strings.Contains(list, "needleword")
			}
			if !found {
				t.Errorf("%s at %d columns: the snippet hides the match:\n%s", name, width, ansi.Strip(m.View().Content))
			}
		}
	}
}

func TestCentreOnMatch(t *testing.T) {
	line := strings.Repeat("a", 50) + "NEEDLE" + strings.Repeat("b", 50)
	if got, want := centreOnMatch(line, "needle", 20), "…"+strings.Repeat("a", 6)+"NEEDLE"+strings.Repeat("b", 6)+"…"; got != want {
		t.Errorf("centreOnMatch = %q, want %q", got, want)
	}
	for _, w := range []int{1, 4, 7, 20, 21} {
		for _, s := range []string{line, strings.Repeat("架", 30) + "needle" + strings.Repeat("架", 30)} {
			if got := centreOnMatch(s, "needle", w); ansi.StringWidth(got) > w {
				t.Errorf("width %d: %q is %d cells", w, got, ansi.StringWidth(got))
			}
		}
	}
}

func TestMemoriesSnippetLayoutFollowsSearchAndWidth(t *testing.T) {
	m, loader := memTestModel(t)
	line := strings.Repeat("fictional ", 30) + "alpha " + strings.Repeat("further ", 30) + "omega"
	loader.cat = oneMemory(line)
	loader.cat.Sources = []memory.SourceStatus{{State: "ok"}}
	openMemoriesForTest(t, m)
	for _, step := range []struct {
		query string
		width int
	}{{"alpha", 50}, {"omega", 50}, {"omega", 30}} {
		m.mem.searchQuery = step.query
		m.applyMemorySearch()
		if list := ansi.Strip(m.memList(step.width, 20)); !strings.Contains(list, step.query) {
			t.Errorf("%s at width %d: stale or missing snippet:\n%s", step.query, step.width, list)
		}
	}
}
