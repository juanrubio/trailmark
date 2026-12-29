package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/project"
)

// shownScreen names what is drawn: "list" and "right" are two panes with that
// one active, "full" is the page of the right one, "narrow list" the
// list alone.
func shownScreen(m *appModel) string {
	rule, view := headerRule(m), viewText(m)
	list, right := "Sessions", "Overview"
	if m.memoriesOpen() {
		list, right = "Memories", "Detail"
	}
	switch {
	case strings.Contains(rule, "━━ "+list) && strings.Contains(rule, "┬"):
		return "list"
	case strings.Contains(rule, "━━ "+right) && strings.Contains(rule, "┬"):
		return "right"
	case strings.Contains(view, "↑↓/jk Scroll"):
		return "full"
	}
	return "narrow list"
}

func assertScreen(t *testing.T, m *appModel, when, want string) {
	t.Helper()
	if got := shownScreen(m); got != want {
		t.Fatalf("%s: the screen is %q, want %q\n%s", when, got, want, viewText(m))
	}
}

func resize(m *appModel, w, h int) { m.Update(tea.WindowSizeMsg{Width: w, Height: h}) }

// inBothViews runs a test in Sessions and in Memories, at 120 columns.
func inBothViews(t *testing.T, test func(t *testing.T, m *appModel)) {
	for _, view := range []string{"Sessions", "Memories"} {
		t.Run(view, func(t *testing.T) {
			m, _ := memTestModel(t)
			if view == "Memories" {
				openMemoriesForTest(t, m)
			}
			test(t, m)
		})
	}
}

func TestFullScreenKeys(t *testing.T) {
	inBothViews(t, func(t *testing.T, m *appModel) {
		for _, step := range []struct{ key, want string }{
			{"enter", "right"}, {"enter", "full"}, {"enter", "full"}, {"tab", "full"}, {"shift+tab", "full"},
			{"esc", "right"}, {"enter", "full"}, {"q", "right"}, {"tab", "list"}, {"tab", "right"}, {"enter", "full"},
			{"esc", "right"}, {"esc", "list"},
		} {
			send(m, step.key)
			assertScreen(t, m, step.key, step.want)
		}
	})
}

func TestFullScreenIsNamedInTheFooter(t *testing.T) {
	inBothViews(t, func(t *testing.T, m *appModel) {
		has := func(when string, want bool, hints ...string) {
			t.Helper()
			for _, hint := range hints {
				if got := strings.Contains(viewText(m), hint); got != want {
					t.Errorf("%s: %q is shown %v", when, hint, got)
				}
			}
		}
		has("list active", false, "Enter Full screen", "Esc Two panes")
		send(m, "enter")
		has("right pane active", true, "Enter Full screen")
		has("right pane active", false, "Esc Two panes")
		send(m, "enter")
		has("full screen", true, "Esc Two panes")
		has("full screen", false, "Enter Full screen", "Enter Open", "Tab ", "Esc Back")
		resize(m, 80, 40)
		has("a narrow terminal", true, "Esc Back")
		has("a narrow terminal", false, "Enter Full screen", "Esc Two panes")
	})
}

func TestFullScreenReturnsFromWhatOpensOverIt(t *testing.T) {
	inBothViews(t, func(t *testing.T, m *appModel) {
		routes := map[string][]string{
			"settings": {",", "esc"}, "help": {"?", "esc"}, "project": {"p", "esc"}, "harness": {"h", "esc"}, "the other view": {"m", "m"},
			"all harnesses": {"h", "enter"}, "transcript": {"t", "esc"}, "sheet": {"r", "esc"}, "copy": {"c", "esc"},
			"when": {"w", "esc"}, "search": {"s", "esc"}, "refresh": {"R"},
		}
		if m.memoriesOpen() {
			routes = map[string][]string{
				"settings": {",", "esc"}, "help": {"?", "esc"}, "project": {"p", "esc"}, "harness": {"h", "esc"}, "the other view": {"m", "m"},
				"all harnesses": {"h", "enter"}, "sources": {"i", "esc"}, "filter": {"/", "esc"}, "search": {"s", "esc"}, "source": {"v", "v"},
			}
		}
		send(m, "enter")
		send(m, "enter")
		for name, keys := range routes {
			for _, k := range keys {
				send(m, k)
				m.View()
			}
			assertScreen(t, m, name, "full")
		}
		send(m, "esc")
		assertScreen(t, m, "after all of them", "right")
	})
}

func TestFullScreenReturnsFromTmux(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	f.panes = somePanes()
	send(m, "enter")
	send(m, "enter")
	deliver(t, m, press(m, "x"))
	if m.tmux == nil {
		t.Fatal("the tmux screen is not open")
	}
	send(m, "esc")
	assertScreen(t, m, "tmux", "full")
}

func TestFullScreenEndsWhenTheSessionIsNoLongerListed(t *testing.T) {
	for name, act := range map[string]func(m *appModel){
		"another project": func(m *appModel) {
			send(m, "p")
			typeText(m, "music")
			send(m, "enter")
		},
		"a scan": func(m *appModel) {
			row, _ := m.selected()
			var rest []index.SessionRow
			for _, s := range m.sessions {
				if s.SourcePath != row.row.SourcePath {
					rest = append(rest, s)
				}
			}
			m.Update(scanDoneMsg{sessions: rest})
		},
		"a scan under a transcript": func(m *appModel) {
			send(m, "t")
			row, _ := m.selected()
			var rest []index.SessionRow
			for _, s := range m.sessions {
				if s.SourcePath != row.row.SourcePath {
					rest = append(rest, s)
				}
			}
			m.Update(scanDoneMsg{sessions: rest})
		},
		"a scan under search results": func(m *appModel) {
			send(m, "s")
			row, _ := m.selected()
			var rest []index.SessionRow
			for _, s := range m.sessions {
				if s.SourcePath != row.row.SourcePath {
					rest = append(rest, s)
				}
			}
			m.Update(scanDoneMsg{sessions: rest})
			send(m, "esc")
		},
		"directories that turn out to be elsewhere": func(m *appModel) {
			m.project, m.manualProject = "/home/dev/repos", true
			m.invalidateCards()
			row, _ := m.selected()
			m.Update(pathsResolvedMsg{gen: 1, paths: map[string]project.Info{
				"/home/dev/repos": {Repo: "/home/dev/repos/.git", Main: "/home/dev/repos"},
				row.row.CWD:       {Repo: row.row.CWD + "/.git", Main: row.row.CWD},
			}})
			if now, ok := m.selected(); ok && now.row.SourcePath == row.row.SourcePath {
				panic("the session is still listed")
			}
		},
		"a refresh": func(m *appModel) {
			row, _ := m.selected()
			var rest []index.SessionRow
			for _, s := range m.sessions {
				if s.SourcePath != row.row.SourcePath {
					rest = append(rest, s)
				}
			}
			m.pending, m.hasPending = rest, true
			m.applyPending()
		},
	} {
		m := testModel(t)
		send(m, "enter")
		send(m, "enter")
		assertScreen(t, m, name, "full")
		act(m)
		assertScreen(t, m, name, "list")
		send(m, "enter")
		resize(m, 80, 40)
		resize(m, 120, 40)
		assertScreen(t, m, name+", later", "right") // nothing is left of it
	}
}

func TestFullScreenEndsWhenTheMemoryIsNoLongerListed(t *testing.T) {
	for name, act := range map[string]func(m *appModel, loader *memLoader){
		"a refresh": func(m *appModel, loader *memLoader) {
			gone, _ := m.mem.selectedEntry()
			cat := memCatalogFixture()
			var rest []memory.Entry
			for _, e := range cat.Entries {
				if e.ID != gone.ID {
					rest = append(rest, e)
				}
			}
			cat.Entries = rest
			loader.cat = cat
			_, load := m.Update(key("R"))
			m.Update(load())
		},
		"another harness": func(m *appModel, _ *memLoader) {
			e, _ := m.mem.selectedEntry()
			send(m, "h")
			for i, o := range m.selectorOptions() {
				if o.label != "All harnesses" && !strings.Contains(o.label, providerLabel(e.Provider)) {
					m.selCursor = i
				}
			}
			send(m, "enter")
		},
	} {
		m, loader := memTestModel(t)
		openMemoriesForTest(t, m)
		send(m, "enter")
		send(m, "enter")
		assertScreen(t, m, name, "full")
		act(m, loader)
		assertScreen(t, m, name, "list")
	}
}

func TestFullScreenStaysAtEveryWidth(t *testing.T) {
	inBothViews(t, func(t *testing.T, m *appModel) {
		send(m, "enter")
		send(m, "enter")
		for _, w := range []int{80, 120, 114, 113, 200} {
			resize(m, w, 40)
			assertScreen(t, m, fmt.Sprint(w, " columns"), "full")
		}
		send(m, "esc")
		assertScreen(t, m, "esc", "right")
		// A page that a narrow terminal opened becomes two panes.
		send(m, "esc")
		resize(m, 80, 40)
		send(m, "enter")
		assertScreen(t, m, "narrow", "full")
		resize(m, 120, 40)
		assertScreen(t, m, "widened", "right")
		// In a narrow terminal there are no two panes to return to.
		send(m, "enter")
		resize(m, 80, 40)
		send(m, "esc")
		assertScreen(t, m, "esc in a narrow terminal", "narrow list")
		resize(m, 120, 40)
		assertScreen(t, m, "widened after that", "list")
	})
}

func TestSearchResultsAreStillUnderAnOverviewOpenedFromThem(t *testing.T) {
	m := peekModel(t)
	for _, k := range []string{"enter", "tab"} {
		send(m, k)
		assertScreen(t, m, k, "full")
	}
	resize(m, 80, 40)
	resize(m, 120, 40)
	assertScreen(t, m, "resized", "full")
	if strings.Contains(viewText(m), "Two panes") {
		t.Error("esc returns to the results, not to two panes")
	}
	send(m, "esc")
	if m.peeking() || m.search == nil {
		t.Fatal("esc must return to the results")
	}
	send(m, "esc")
	assertScreen(t, m, "after the results", "list")

	// The same over a full screen.
	m = testModel(t)
	send(m, "enter")
	send(m, "enter")
	typeSearch(m, "investigate")
	send(m, "enter")
	if !m.peeking() {
		t.Fatal("no overview over the results")
	}
	send(m, "esc")
	send(m, "esc")
	assertScreen(t, m, "full screen under the results", "full")
}

// paragraphs have a marker each and wrap differently at every width.
func paragraphs(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "mark%03d %s\n\n", i, strings.Repeat("some words that go on ", 4+i%9))
	}
	return b.String()
}

// topText is the first row below the header.
func topText(m *appModel) string {
	_, _, x, y := m.viewport()
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	row := []rune(rows[y+2])[x:]
	if s := string(row); strings.Contains(s, " │ ") {
		return strings.TrimSpace(s[strings.Index(s, " │ ")+len(" │ "):])
	}
	return strings.TrimSpace(string(row))
}

func longTexts(t *testing.T, view string) *appModel {
	t.Helper()
	if view == "Memories" {
		m, _ := withMemory(t, paragraphs(80))
		return m
	}
	m := overviewOf(t, paragraphs(20), "short", paragraphs(80))
	m.deps.overview = func(context.Context, string) (*index.Overview, error) { return m.detail, nil }
	m.width, m.overviewOpen, m.focus = 120, false, focusList
	return m
}

func TestTheTextAtTheTopStaysThereWhenTheWidthChanges(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		for _, source := range []bool{false, true} {
			t.Run(fmt.Sprint(view, " source ", source), func(t *testing.T) {
				m := longTexts(t, view)
				if source {
					send(m, "v")
				}
				send(m, "enter")
				// To the first row of a paragraph, so that it is known what
				// must stay at the top.
				seen := 0
				for range 400 {
					send(m, "j")
					if top := topText(m); strings.Contains(top, "mark") {
						if seen++; seen == 25 {
							break
						}
					}
				}
				_, want, found := strings.Cut(topText(m), "mark")
				if !found {
					t.Fatalf("no marker at the top: %q", topText(m))
				}
				want = "mark" + want[:3]
				check := func(when string) {
					t.Helper()
					if got := topText(m); !strings.Contains(got, want) {
						t.Fatalf("%s: %q is at the top, not %s", when, got, want)
					}
				}
				for i := range 6 {
					send(m, "enter")
					check(fmt.Sprint("full screen ", i))
					send(m, "esc")
					check(fmt.Sprint("two panes ", i))
				}
				for w := 120; w < 260; w += 9 {
					resize(m, w, 40)
				}
				for w := 260; w > 60; w -= 9 {
					resize(m, w, 40)
				}
				resize(m, 120, 40)
				check("after many sizes")
				send(m, "enter")
				resize(m, 80, 40)
				check("full screen in a narrow terminal")
				for _, k := range []string{"?", ",", "m"} {
					send(m, k)
					resize(m, 170, 40)
					resize(m, 120, 40)
					send(m, map[string]string{"?": "esc", ",": "esc", "m": "m"}[k])
					check("resized under " + k)
				}
			})
		}
	}
}

// A row in the middle of a paragraph stays in the rows shown, and going
// back and forth ends where it began.
func TestChangingTheWidthDoesNotDrift(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		m := longTexts(t, view)
		send(m, "enter")
		for range 97 {
			send(m, "j")
			m.View()
		}
		before := topText(m)
		for range 8 {
			send(m, "enter")
			m.View()
			send(m, "esc")
			m.View()
		}
		if got := topText(m); got != before {
			t.Errorf("%s: %q is at the top, not %q", view, got, before)
		}
	}
}

func TestTheTopStaysTheTop(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		m := longTexts(t, view)
		first := topText(m)
		send(m, "enter")
		send(m, "enter")
		resize(m, 80, 40)
		send(m, "esc")
		resize(m, 120, 40)
		if got := topText(m); got != first {
			t.Errorf("%s: %q is at the top, not %q", view, got, first)
		}
	}
}

func TestAMatchInViewStaysInViewInFullScreen(t *testing.T) {
	m := longTexts(t, "Sessions")
	send(m, "enter")
	findInOverview(m, "mark055")
	for _, k := range []string{"enter", "esc", "enter"} {
		send(m, k)
		if !strings.Contains(viewText(m), "mark055 some") {
			t.Fatalf("%s: the match is not in view", k)
		}
	}
	// One that was scrolled away does not pull the text back.
	for range 5 {
		send(m, "pgup")
	}
	before := topText(m)
	if strings.Contains(viewText(m), "mark055 some") {
		t.Fatal("the match is still in view")
	}
	resize(m, 200, 40)
	resize(m, 120, 40)
	if got := topText(m); got != before {
		t.Errorf("%q is at the top, not %q", got, before)
	}
}

func TestMemoriesInputsLeaveFullScreenForTheList(t *testing.T) {
	for _, input := range []string{"/", "s"} {
		m := longTexts(t, "Memories")
		send(m, "enter")
		send(m, "enter")
		for range 60 {
			send(m, "j")
			m.View()
		}
		before := topText(m)
		send(m, input)
		assertScreen(t, m, input, "list")
		send(m, "esc")
		assertScreen(t, m, input+" esc", "full")
		if got := topText(m); got != before {
			t.Errorf("%s: %q is at the top, not %q", input, got, before)
		}
		send(m, input)
		typeText(m, "mark")
		send(m, "enter")
		assertScreen(t, m, input+" enter", "list")
	}
}

func TestFullScreenShowsTheWholeWidth(t *testing.T) {
	m := longTexts(t, "Sessions")
	send(m, "enter")
	send(m, "enter")
	view := viewText(m)
	if !strings.Contains(view, "[r] Resume") || !strings.Contains(view, "[n] Clean session") {
		t.Errorf("the actions must stay at the bottom:\n%s", view)
	}
	if !strings.Contains(view, "mark000 "+strings.TrimSpace(strings.Repeat("some words that go on ", 4))) {
		t.Errorf("the text must use the width:\n%s", view)
	}
}

func TestFullScreenEndsWhenNoSessionIsLeft(t *testing.T) {
	m := testModel(t)
	send(m, "enter")
	send(m, "enter")
	m.pending, m.hasPending = nil, true
	m.applyPending()
	assertScreen(t, m, "no sessions", "list")
	send(m, "tab")
	if strings.Contains(viewText(m), "Full screen") {
		t.Error("there is nothing to show in full screen")
	}
	send(m, "enter")
	assertScreen(t, m, "enter without a session", "right")

	m, loader := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "enter")
	send(m, "enter")
	loader.cat = &memory.Catalog{}
	_, load := m.Update(key("R"))
	m.Update(load())
	assertScreen(t, m, "no memories", "list")
	send(m, "tab")
	if strings.Contains(viewText(m), "Full screen") {
		t.Error("there is nothing to show in full screen")
	}
	send(m, "enter")
	assertScreen(t, m, "enter without a memory", "right")
}

// Text that fits in full screen starts at its top there, but the place
// in the pane is not lost.
func TestThePlaceIsKeptWhenFullScreenShowsEverything(t *testing.T) {
	for _, view := range []string{"Sessions", "Memories"} {
		var m *appModel
		if view == "Memories" {
			m, _ = withMemory(t, paragraphs(9))
		} else {
			m = overviewOf(t, "short", "short", paragraphs(9))
			m.width, m.overviewOpen, m.focus = 120, false, focusList
		}
		resize(m, 120, 32)
		first := topText(m)
		send(m, "enter")
		for range 6 {
			send(m, "j")
			m.View()
		}
		before := topText(m)
		if before == first {
			t.Fatalf("%s: nothing to scroll", view)
		}
		send(m, "enter")
		resize(m, 200, 80)
		if got := topText(m); got != first {
			t.Fatalf("%s: %q is at the top of all the text, not %q", view, got, first)
		}
		resize(m, 120, 32)
		send(m, "esc")
		if got := topText(m); got != before {
			t.Errorf("%s: %q is at the top, not %q", view, got, before)
		}
		if view == "Memories" {
			continue // Enter goes on where reading stopped
		}
		// Opened again, the overview starts at the top and stays there.
		send(m, "enter")
		resize(m, 80, 80)
		send(m, "esc")
		send(m, "enter")
		resize(m, 80, 32)
		resize(m, 120, 32)
		if got := topText(m); got != first {
			t.Errorf("%q is at the top after opening it again, not %q", got, first)
		}
	}
}

// Every row of a view, the details included, is found again at another
// width: the rows shown there have the text that was at the top.
func TestEveryRowIsFoundAgainAtAnotherWidth(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("a line of the source that goes on for long ", 9))
	open := map[string]func(t *testing.T) *appModel{
		"Sessions": func(t *testing.T) *appModel {
			m := overviewOf(t, paragraphs(3), "short", paragraphs(4))
			m.width, m.overviewOpen, m.focus = 120, false, focusList
			return m
		},
		"Memories": func(t *testing.T) *appModel {
			m, loader := memTestModel(t)
			for i := range loader.cat.Entries {
				e := &loader.cat.Entries[i]
				for n := range 12 {
					e.References = append(e.References, memory.Reference{Raw: fmt.Sprintf("ref%02d %s", n, long), Kind: "note"})
				}
			}
			openMemoriesForTest(t, m)
			selectMemoryForTest(t, m, "e-note")
			return m
		},
		"Memories source": func(t *testing.T) *appModel {
			m, loader := withMemory(t, "")
			e := loader.cat.Entries[0]
			e.Text = long + "\n\n" + long + "\nend"
			e.RawText, e.TextLine, e.StartLine, e.EndLine = e.Text, 0, 1, 4
			loader.cat.Entries[0] = e
			_, load := m.Update(key("R"))
			m.Update(load())
			send(m, "v")
			return m
		},
	}
	for name, start := range open {
		m := start(t)
		send(m, "enter")
		resize(m, 120, 13) // little fits, so that every row can be at the top
		for row := 0; row < 200; row++ {
			before := topText(m)
			words := strings.Fields(before)
			send(m, "enter")
			full := topText(m)
			if row > 0 && len(words) > 0 && !strings.Contains(full, words[0]) && !(atTheEnd(m) && strings.Contains(viewText(m), words[0])) {
				t.Errorf("%s, row %d: %q is at the top, not the text of %q", name, row, full, before)
			}
			send(m, "esc")
			if got := topText(m); got != before {
				t.Fatalf("%s, row %d: %q is at the top, not %q", name, row, got, before)
			}
			send(m, "j")
			if m.View(); m.overviewScroll+memScroll(m) != row+1 {
				if row < 20 {
					t.Errorf("%s: only %d rows", name, row)
				}
				break // the end
			}
		}
	}
}

func atTheEnd(m *appModel) bool {
	if m.mem == nil {
		return m.overviewScroll+m.overviewViewportHeight >= len(m.overviewLayout.lines)
	}
	return m.mem.detailScroll+m.mem.detailHeight >= len(m.mem.layout.lines)
}

func memScroll(m *appModel) int {
	if m.mem == nil {
		return 0
	}
	return m.mem.detailScroll
}

// A place in one layout is the row it was taken from, whatever the row
// shows, and a row of any other layout of the same text.
func TestAPlaceLeadsBackToItsRow(t *testing.T) {
	m := overviewOf(t, "typed\n\nwith blank lines at the end\n\n\n", "short", numbered(0, 6)+paragraphs(5))
	for i := range m.sessions {
		m.sessions[i].ParentID, m.sessions[i].ForkedFrom = "parent", "source" // rows after the last text
	}
	m.invalidateCards()
	m.expanded = map[string]bool{}
	m.width, m.overviewOpen, m.focus = 120, false, focusOverview
	var overviews []overviewLayout
	for _, w := range []int{120, 80, 200, 50} {
		for _, source := range []bool{false, true} {
			m.showSource = source
			resize(m, w, 40)
			overviews = append(overviews, m.overviewLayout)
		}
	}
	for i, l := range overviews {
		if last := l.blocks[len(l.blocks)-1]; last.end == len(l.lines) {
			t.Fatal("no rows after the last text")
		}
		for row := range l.lines {
			spot := l.spot(row)
			if got := l.row(spot); got != row {
				t.Errorf("overview %d: row %d became %d (%+v)", i, row, got, *spot)
			}
			for j, other := range overviews {
				if got := other.row(spot); got < 0 || got >= len(other.lines) {
					t.Errorf("overview %d: row %d became %d of %d in %d", i, row, got, len(other.lines), j)
				}
			}
		}
	}

	long := strings.TrimSpace(strings.Repeat("a line that goes on for long ", 12))
	m, _ = withMemory(t, "# Title\n\n"+long+"\n\n\n- "+long+"\n- "+long+"\n\n"+long)
	e, _ := m.mem.selectedEntry()
	var memories []memLayout
	for _, w := range []int{120, 80, 200, 50} {
		for _, raw := range []bool{false, true} {
			m.mem.raw = raw
			resize(m, w, 40)
			lines := m.memDetailLines(e, m.memDetailWidth())
			memories = append(memories, memLayout{lines: lines, bodyStart: m.mem.bodyStart, bodyEnd: m.mem.bodyEnd, raw: raw})
		}
	}
	for i, l := range memories {
		for row := range l.lines {
			spot := *l.spot(row)
			if got := l.row(spot, e); got != row {
				t.Errorf("memory %d: row %d became %d (%+v)", i, row, got, spot)
			}
			for j, other := range memories {
				if got := other.row(spot, e); got < 0 || got >= len(other.lines) {
					t.Errorf("memory %d: row %d became %d of %d in %d", i, row, got, len(other.lines), j)
				}
			}
		}
	}
}

// A narrower pane needs more rows for the text above a match, which
// must not push it out of sight.
func TestAMatchAtTheBottomStaysInViewInTwoPanes(t *testing.T) {
	m := longTexts(t, "Sessions")
	send(m, "enter")
	send(m, "enter")
	findInOverview(m, "mark055")
	for !strings.Contains(topText(m), "mark05") {
		send(m, "j")
	}
	for strings.Contains(viewText(m), "mark055 some") {
		send(m, "k")
	}
	send(m, "j") // the match is on the last row
	if !strings.Contains(viewText(m), "mark055 some") {
		t.Fatal("the match is not in view")
	}
	send(m, "esc")
	if !strings.Contains(viewText(m), "mark055 some") {
		t.Error("the match is out of view in two panes")
	}
	resize(m, 80, 24)
	if !strings.Contains(viewText(m), "mark055 some") {
		t.Error("the match is out of view in a small terminal")
	}
}
