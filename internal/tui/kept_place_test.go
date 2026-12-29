package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/memory"
)

// shortTexts fit a tall screen and not a usual one.
func shortTexts(t *testing.T, view string) *appModel {
	t.Helper()
	if view == "Memories" {
		m, _ := withMemory(t, paragraphs(9))
		return m
	}
	m := overviewOf(t, "short", "short", paragraphs(9))
	m.width, m.overviewOpen, m.focus = 120, false, focusList
	return m
}

func pressAll(m *appModel, keys ...string) {
	for _, k := range keys {
		send(m, k)
		m.View()
	}
}

func times(n int, k string) []string { return strings.Fields(strings.Repeat(k+" ", n)) }

// downInFullScreen reads on in the right pane, then fills a tall screen,
// which shows all the text. It returns what was at the top.
func downInFullScreen(m *appModel) (top string) {
	resize(m, 120, 32)
	pressAll(m, "enter")
	pressAll(m, times(6, "j")...)
	top = topText(m)
	pressAll(m, "enter")
	resize(m, 200, 80)
	return top
}

func TestAKeyThatMovesNothingKeepsThePlace(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		for _, k := range []string{"j", "k", "pgdown", "pgup"} {
			m := shortTexts(t, view)
			before := downInFullScreen(m)
			pressAll(m, k)
			resize(m, 120, 32)
			pressAll(m, "esc")
			if got := topText(m); got != before {
				t.Errorf("%s, %s with all the text shown: %q is at the top, not %q", view, k, got, before)
			}
		}
		// The same at the end of a longer text.
		m := longTexts(t, view)
		resize(m, 120, 32)
		pressAll(m, "enter")
		for !atTheEnd(m) {
			pressAll(m, "j")
		}
		pressAll(m, "k", "k", "k")
		before := topText(m)
		pressAll(m, "enter")
		resize(m, 200, 60)
		if !atTheEnd(m) {
			t.Fatalf("%s: not at the end", view)
		}
		pressAll(m, "j", "pgdown")
		resize(m, 120, 32)
		pressAll(m, "esc")
		if got := topText(m); got != before {
			t.Errorf("%s, down at the end: %q is at the top, not %q", view, got, before)
		}
	}
}

func TestAKeyThatMovesForgetsThePlace(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		m := shortTexts(t, view)
		downInFullScreen(m)
		resize(m, 200, 20)
		pressAll(m, "k", "j", "j", "j", "j")
		words := strings.Fields(topText(m))
		if len(words) == 0 {
			pressAll(m, "j")
			words = strings.Fields(topText(m))
		}
		resize(m, 120, 20)
		if got := topText(m); !strings.Contains(got, words[0]) {
			t.Errorf("%s: %q is at the top, not %q", view, got, words)
		}
	}
}

func TestANewTextForgetsThePlace(t *testing.T) {
	m := shortTexts(t, "Sessions")
	first := topText(m)
	downInFullScreen(m)
	m.detail = &index.Overview{InitialRequest: "short", LatestUser: "short", LatestAssistant: paragraphs(30)}
	m.View()
	resize(m, 120, 32)
	if got := topText(m); got != first {
		t.Errorf("%q is at the top of a new text, not %q", got, first)
	}
}

func TestThePlaceIsKeptUnderWhatOpensOverIt(t *testing.T) {
	for _, k := range []string{"s", "m", "p"} {
		m, _ := memTestModel(t)
		reply := &index.Overview{InitialRequest: "short", LatestUser: "short", LatestAssistant: paragraphs(9)}
		m.deps.overview = func(context.Context, string) (*index.Overview, error) { return reply, nil }
		m.detail = reply
		before := downInFullScreen(m)
		pressAll(m, k)
		resize(m, 120, 32)
		pressAll(m, "esc")
		assertScreen(t, m, "esc from "+k, "full")
		pressAll(m, "esc")
		if got := topText(m); got != before {
			t.Errorf("%s: %q is at the top, not %q", k, got, before)
		}
	}
}

func TestAMatchInViewStaysInViewFromTheTop(t *testing.T) {
	m := longTexts(t, "Sessions")
	pressAll(m, "enter", "enter")
	marks := regexp.MustCompile(`mark\d+`).FindAllString(viewText(m), -1)
	last := marks[len(marks)-1]
	findInOverview(m, last)
	if m.overviewScroll != 0 {
		t.Fatal("the match was not in view")
	}
	pressAll(m, "esc")
	if !strings.Contains(viewText(m), last+" some") {
		t.Errorf("the match %s is out of view in two panes", last)
	}
}

func TestAMatchStaysInViewWithLessHeight(t *testing.T) {
	m := longTexts(t, "Sessions")
	pressAll(m, "enter", "enter")
	marks := regexp.MustCompile(`mark\d+`).FindAllString(viewText(m), -1)
	last := marks[len(marks)-1]
	findInOverview(m, last)
	resize(m, 120, 20)
	if !strings.Contains(viewText(m), last+" some") {
		t.Errorf("the match %s is out of view", last)
	}
}

func TestAMatchInAMemoryStaysInView(t *testing.T) {
	m, _ := withMemory(t, paragraphs(80))
	searchFor(t, m, "mark055")
	pressAll(m, "enter", "enter", "n")
	assertScreen(t, m, "n", "full")
	in := func() bool { return strings.Contains(viewText(m), "mark055 some") }
	if !in() {
		t.Fatal("n does not lead to the match")
	}
	for in() {
		pressAll(m, "k")
	}
	pressAll(m, "j") // the match is on the last row
	pressAll(m, "esc")
	if !in() {
		t.Error("the match is out of view in two panes")
	}
	resize(m, 120, 24)
	if !in() {
		t.Error("the match is out of view with less height")
	}
	// One that was scrolled away does not pull the text back.
	pressAll(m, "enter")
	pressAll(m, times(4, "pgup")...)
	if in() {
		t.Fatal("the match is still in view")
	}
	before := topText(m)
	resize(m, 200, 24)
	resize(m, 120, 24)
	if got := topText(m); got != before {
		t.Errorf("%q is at the top, not %q", got, before)
	}
}

func TestAnotherMemoryForgetsThePlace(t *testing.T) {
	m, loader := withMemory(t, paragraphs(40))
	cat := oneMemory(paragraphs(40))
	other := cat.Entries[0]
	other.ID, other.DocumentID, other.Title = "e-two", "d-two", "Another note"
	loader.cat = &memory.Catalog{Entries: append(cat.Entries, other)}
	_, load := m.Update(key("R"))
	m.Update(load())
	selectMemoryForTest(t, m, "e-one")
	resize(m, 120, 24)
	first := topText(m)
	pressAll(m, "enter")
	pressAll(m, times(20, "j")...)
	pressAll(m, "tab")
	resize(m, 200, 200) // shows all the text
	resize(m, 80, 40)   // shows only the list
	selectMemoryForTest(t, m, "e-two")
	selectMemoryForTest(t, m, "e-one")
	resize(m, 120, 24)
	if got := topText(m); got != first {
		t.Errorf("%q is at the top of a memory selected again, not %q", got, first)
	}
}

func TestTheSourceLeadsToTheSameFormattedText(t *testing.T) {
	m := longTexts(t, "Memories")
	pressAll(m, "enter")
	pressAll(m, times(30, "j")...)
	pressAll(m, "v")
	pressAll(m, times(24, "j")...)
	for !strings.HasPrefix(topText(m), "mark") && !strings.Contains(topText(m), " mark") {
		pressAll(m, "j")
	}
	mark := regexp.MustCompile(`mark\d+`).FindString(topText(m))
	pressAll(m, "v")
	if got := topText(m); !strings.Contains(got, mark) {
		t.Errorf("%q is at the top of the formatted text, not %s", got, mark)
	}
}

func TestFullScreenStaysIfTheSessionIsListedAgain(t *testing.T) {
	m := testModel(t)
	pressAll(m, "enter", "enter")
	all := m.sessions
	row, _ := m.selected()
	var rest []index.SessionRow
	for _, s := range all {
		if s.SourcePath != row.row.SourcePath {
			rest = append(rest, s)
		}
	}
	pressAll(m, "s")
	m.applySessions(rest)
	m.applySessions(all)
	pressAll(m, "esc")
	assertScreen(t, m, "listed again when the search closes", "full")
}

func TestFullScreenEndsWhenTheMemoryBelongsElsewhere(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.app, f.module)
	m.project = "current"
	_, load := m.Update(key("m"))
	_, after := m.Update(load())
	for {
		e, ok := m.mem.selectedEntry()
		if !ok || e.ProjectCWD == f.module {
			break
		}
		send(m, "j")
	}
	pressAll(m, "enter", "enter")
	assertScreen(t, m, "before", "full")
	runMemoryCmds(m, after)
	assertScreen(t, m, "the folder is a project of its own", "list")
}

func TestFullScreenUnderResultsStaysWhenTheTerminalIsWidened(t *testing.T) {
	m := testModel(t)
	pressAll(m, "enter", "enter")
	resize(m, 80, 40)
	typeSearch(m, "investigate")
	pressAll(m, "enter")
	if !m.peeking() {
		t.Fatal("no overview over the results")
	}
	resize(m, 120, 40)
	pressAll(m, "esc", "esc")
	assertScreen(t, m, "after the results", "full")
}

func TestThePlaceIsKeptWhenTheListUnderItChanged(t *testing.T) {
	reply := &index.Overview{InitialRequest: "short", LatestUser: "short", LatestAssistant: paragraphs(9)}
	for name, act := range map[string]func(m *appModel){
		"another overview from the results": func(m *appModel) {
			typeSearch(m, "investigate")
			pressAll(m, "enter")
			if !m.peeking() {
				t.Fatal("no overview over the results")
			}
			pressAll(m, "esc", "esc")
		},
		"another harness and back": func(m *appModel) {
			c, _ := m.selected()
			pressAll(m, "h")
			for i, o := range m.selectorOptions() {
				if strings.Contains(o.label, providerLabel(c.row.Provider)) {
					m.selCursor = i
				}
			}
			pressAll(m, "enter")
		},
	} {
		m := testModel(t)
		m.deps.overview = func(context.Context, string) (*index.Overview, error) { return reply, nil }
		m.detail = reply
		before := downInFullScreen(m)
		act(m)
		assertScreen(t, m, name, "full")
		resize(m, 120, 32)
		pressAll(m, "esc")
		if got := topText(m); got != before {
			t.Errorf("%s: %q is at the top, not %q", name, got, before)
		}
	}
}

func TestAFindLeavesTheOldPlace(t *testing.T) {
	m := longTexts(t, "Sessions")
	pressAll(m, "enter")
	pressAll(m, times(6, "j")...)
	pressAll(m, "enter")
	findInOverview(m, "mark055")
	m.overviewFind = overviewFindState{}
	m.View()
	before := topText(m)
	resize(m, 200, 40)
	resize(m, 120, 40)
	if got := topText(m); got != before {
		t.Errorf("%q is at the top, not %q", got, before)
	}
}

func TestAMatchInAMemoryLeavesTheOldPlace(t *testing.T) {
	m, _ := withMemory(t, paragraphs(80))
	searchFor(t, m, "mark055")
	pressAll(m, "enter")
	pressAll(m, times(6, "j")...)
	pressAll(m, "enter", "n", "v")
	if !strings.Contains(viewText(m), "mark055 some") {
		t.Errorf("the formatted text begins with %q", topText(m))
	}
}

func TestTheFormattedTextIsWhereTheMatchWas(t *testing.T) {
	var text strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&text, "mark%04d\n", i) // many short lines make few rows
	}
	m, _ := withMemory(t, text.String())
	searchFor(t, m, "mark1500")
	pressAll(m, "enter", "n")
	top := topText(m)
	mark := regexp.MustCompile(`mark\d+`).FindString(top)
	pressAll(m, "v")
	rows := strings.Join(strings.Split(viewText(m), "\n")[:8], "\n")
	if mark == "" || !strings.Contains(rows, mark) {
		t.Errorf("%q was at the top, now it is:\n%s", top, rows)
	}
}

func TestAnotherScopeForgetsThePlace(t *testing.T) {
	m := shortTexts(t, "Memories")
	first := topText(m)
	downInFullScreen(m)
	m.adoptScope(memScope{})
	resize(m, 120, 32)
	if got := topText(m); got != first {
		t.Errorf("%q is at the top, not %q", got, first)
	}
}
