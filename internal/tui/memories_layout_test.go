package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestMemoriesTabsAndNewlinesKeepTheLayout(t *testing.T) {
	m, loader := memTestModel(t)
	tabs := strings.Repeat("\t", 9)
	loader.cat = &memory.Catalog{Sources: []memory.SourceStatus{{State: "ok"}}, Entries: []memory.Entry{{
		ID: "e-tab", DocumentID: "d-tab", Path: "/fake/memory/tab.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Tabbed" + tabs + "title\nsecond", Description: "a\tb",
		StartLine: 1, EndLine: 1,
		Text: "needle" + tabs + "after the tabs in a long snippet line", RawText: "needle" + tabs + "after the tabs in a long snippet line",
		ProjectCWD: "/home/dev/odd\tproject\nname", ProjectEvidence: "rollout-header",
	}}}
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "needle")
	send(m, "enter")

	card := m.memCardLines(loader.cat.Entries[0], true, 40)
	if len(card) != 3 {
		t.Fatalf("card has %d rows, want 3", len(card))
	}
	for i, row := range card {
		if strings.Contains(row, "\n") || lipgloss.Width(row) != 40 {
			t.Errorf("card row %d is not one 40-cell line: %q", i, ansi.Strip(row))
		}
	}
	// Every body row of the wide layout puts the divider in the same
	// column, and no field spills onto an extra row.
	list := m.memList(50, 30)
	for _, row := range strings.Split(list, "\n") {
		if strings.Contains(row, "\t") || lipgloss.Width(row) > 50 {
			t.Errorf("list row overflows its pane: %q", ansi.Strip(row))
		}
	}
	if got := len(strings.Split(list, "\n")); got != 6 {
		t.Errorf("list has %d rows, want card, match count, snippet and blank (6):\n%s", got, ansi.Strip(list))
	}
	column := -1
	for _, row := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		before, _, found := strings.Cut(row, "│")
		if !found {
			continue
		}
		if column < 0 {
			column = lipgloss.Width(before)
		} else if lipgloss.Width(before) != column {
			t.Errorf("divider moved from column %d to %d: %q", column, lipgloss.Width(before), row)
		}
	}
	if column < 0 {
		t.Fatal("wide layout must draw a divider")
	}
}

func TestMemoriesTabbedCodeBlockKeepsItsRightEnd(t *testing.T) {
	m, loader := memTestModel(t)
	body := "```go\n" + strings.Repeat("\t", 8) + "return somethingQuiteLong(alpha, beta, gamma, delta, epsilon, zeta, eta, theta) // end\n```\n"
	loader.cat = oneMemory(body)
	loader.cat.Sources = []memory.SourceStatus{{State: "ok"}}
	openMemoriesForTest(t, m)
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"somethingQuiteLong(alpha,", "theta)", "// end"} {
		if !strings.Contains(view, want) {
			t.Errorf("rendered code block lost %q:\n%s", want, view)
		}
	}
	send(m, "c")
	if got := m.deps.copier.(*fakeClipboard).text; !strings.Contains(got, strings.Repeat("\t", 8)+"return") {
		t.Errorf("copied text must keep its tabs: %q", got)
	}
}

func TestMemorySourcesListSkippedSymlinks(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat.Sources[0].Skipped = []string{"/fake/projects/a/memory: symlinked folder not followed\x1b[31m\nsecond"}
	openMemoriesForTest(t, m)
	send(m, "i")
	view := m.View().Content
	if !strings.Contains(ansi.Strip(view), "symlinked folder not followed second") || strings.Contains(view, "\x1b[31m\n") {
		t.Errorf("skipped symlink missing or unsanitized:\n%s", ansi.Strip(view))
	}
}
