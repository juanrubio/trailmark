package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestEveryKeyHintShowsFromEightyColumns(t *testing.T) {
	list := []string{"↑↓/jk Select", "Enter Overview", "p Project", "w When", "h Harness", "/ Filter", "t Transcript", "s Search", "m Memories", "? Help", "q Quit"}
	overview := []string{"↑↓/jk Scroll", "PgUp/PgDown Page", "/ Find", "[ ] Matches", "e Work", "Esc Back", "? Help"}
	search := []string{"↑↓/jk Select", "Enter Open", "/ Edit query", "a All time", "P All projects", "H All harnesses", "Esc Back"}
	memories := []string{"↑↓/jk Select", "Enter Open", "Tab Focus", "/ Filter", "s Search", "n/N Matches", "h Harness", "p Project", "a Categories", "v Raw/rendered", "o Open reference", "c Copy", "i Sources", "R Refresh", "? Help", "m Sessions", "Esc Back"}
	for width := 80; width <= 200; width++ {
		check := func(name string, m *appModel, hints []string) {
			t.Helper()
			m.width, m.height = width, 24
			view := ansi.Strip(m.View().Content)
			for _, hint := range hints {
				if !strings.Contains(view, hint) {
					t.Errorf("%s at %d columns: %q missing", name, width, hint)
				}
			}
			assertFrameGutters(t, m, m.View().Content)
		}
		check("list", testModel(t), list)
		m := testModel(t)
		m.width = width
		send(m, "enter")
		check("overview", m, overview)
		m = testModel(t)
		m.search = &searchState{ran: true, query: "x"}
		check("search", m, search)
		mem, _ := memTestModel(t)
		openMemoriesForTest(t, mem)
		check("memories", mem, memories)
		if t.Failed() {
			return
		}
	}
}
