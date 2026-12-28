package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
)

// headerRule is the rule under the header, without styles and gutters.
func headerRule(m *appModel) string {
	_, _, x, y := m.viewport()
	row := strings.Split(ansi.Strip(m.View().Content), "\n")[y+1]
	return strings.TrimSuffix(row[x:], strings.Repeat(" ", x))
}

// At 120 columns the list has 53 cells of the rule and the pane beside
// it 62, with the divider between them.
func wantRule(left, right, l, r, joint string) string {
	fill := func(title, line string, w int) string {
		start := line + line + " " + title + " "
		return start + strings.Repeat(line, w-lipgloss.Width(start))
	}
	return fill(left, l, 53) + joint + fill(right, r, 62)
}

func assertActive(t *testing.T, m *appModel, when string, right bool) {
	t.Helper()
	titles := [2]string{"Sessions", "Overview"}
	if m.memoriesOpen() {
		titles = [2]string{"Memories", "Detail"}
	}
	want := wantRule(titles[0], titles[1], "━", "─", "┬")
	if right {
		want = wantRule(titles[0], titles[1], "─", "━", "┬")
	}
	if got := headerRule(m); got != want {
		t.Fatalf("%s:\n got %s\nwant %s", when, got, want)
	}
}

func TestActivePaneIsNamedInTheRule(t *testing.T) {
	for _, memories := range []bool{false, true} {
		m, _ := memTestModel(t)
		left, right := "Sessions", "Overview"
		if memories {
			openMemoriesForTest(t, m)
			left, right = "Memories", "Detail"
		}
		for _, noColor := range []bool{false, true} {
			m.noColor, m.ascii = noColor, false
			assertActive(t, m, left, false)
			m.ascii = true
			if got, want := headerRule(m), wantRule(left, right, "=", "-", "+"); got != want {
				t.Errorf("ASCII, list active:\n got %s\nwant %s", got, want)
			}
			send(m, "tab")
			if got, want := headerRule(m), wantRule(left, right, "-", "=", "+"); got != want {
				t.Errorf("ASCII, %s active:\n got %s\nwant %s", right, got, want)
			}
			m.ascii = false
			assertActive(t, m, right, true)
			send(m, "tab")
		}
	}
}

// The active side is bold and in the accent color, the other muted.
func TestActivePaneRuleColors(t *testing.T) {
	m := testModel(t)
	for _, light := range []bool{false, true} {
		m.noColor, m.lightTheme = false, light
		accent, muted := m.styles().accent.Bold(true), m.styles().muted
		for _, active := range []struct{ title, other string }{{"Sessions", "Overview"}, {"Overview", "Sessions"}} {
			view := m.View().Content
			for _, want := range []string{accent.Render("━━"), accent.Render(" " + active.title + " "), muted.Render(" " + active.other + " ")} {
				if !strings.Contains(view, want) {
					t.Errorf("light=%v, %s active: the rule has no %q", light, active.title, want)
				}
			}
			send(m, "tab")
		}
	}
}

func TestActivePaneRuleMeetsTheDivider(t *testing.T) {
	for _, width := range []int{114, 120, 181} {
		m := testModel(t)
		m.width = width
		_, _, _, y := m.viewport()
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		before, _, found := strings.Cut(rows[y+1], "┬")
		if !found {
			t.Errorf("%d columns: no joint in the rule", width)
			continue
		}
		if got := []rune(rows[y+2])[lipgloss.Width(before)]; got != '│' {
			t.Errorf("%d columns: %q is under the joint", width, got)
		}
	}
}

func TestActivePaneFollowsTheKeys(t *testing.T) {
	m := testModel(t)
	assertActive(t, m, "at launch", false)
	for _, step := range []struct {
		key   string
		right bool
	}{{"tab", true}, {"tab", false}, {"enter", true}, {"esc", false}, {"enter", true}, {"q", false}} {
		send(m, step.key)
		assertActive(t, m, step.key, step.right)
	}

	m, _ = memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "deploy")
	send(m, "enter")
	assertActive(t, m, "search", false)
	for _, step := range []struct {
		key   string
		right bool
	}{{"n", true}, {"esc", false}, {"N", true}, {"tab", false}, {"enter", true}, {"q", false}} {
		send(m, step.key)
		assertActive(t, m, step.key, step.right)
	}
}

func TestActivePaneAcrossTheTwoPaneLimit(t *testing.T) {
	for _, memories := range []bool{false, true} {
		m, _ := memTestModel(t)
		if memories {
			openMemoriesForTest(t, m)
		}
		wide, narrow := tea.WindowSizeMsg{Width: 120, Height: 40}, tea.WindowSizeMsg{Width: 80, Height: 40}
		plain := strings.Repeat("─", 76)
		for _, right := range []bool{false, true} {
			if right {
				send(m, "tab")
			}
			m.Update(narrow)
			if got := headerRule(m); got != plain {
				t.Errorf("memories=%v right=%v: rule with one pane is %s", memories, right, got)
			}
			m.Update(wide)
			assertActive(t, m, fmt.Sprintf("memories=%v, wide again", memories), right)
		}
	}
}

// With one page on screen there is nothing to tell apart.
func TestOnePageKeepsThePlainRule(t *testing.T) {
	m := testModel(t)
	m.overviewOpen, m.focus = true, focusOverview // as over search results
	if got := headerRule(m); got != strings.Repeat("─", 116) {
		t.Errorf("rule over a full-screen overview is %s", got)
	}
}

func TestSelectedCardIsQuieterBesideTheActivePane(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	c, _ := m.selected()
	e, _ := m.mem.selectedEntry()
	cards := map[string]func(selected bool) []string{
		"session": func(selected bool) []string { return m.cardLines(c, selected, 50) },
		"memory":  func(selected bool) []string { return m.memCardLines(e, selected, 50) },
	}
	for _, theme := range []string{"green", "blue", "amber", "monokai"} {
		for _, light := range []bool{false, true} {
			m.themeName, m.lightTheme, m.noColor = theme, light, false
			p := m.palette()
			fill := func(hex string) string {
				var r, g, b int
				fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
				return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
			}
			for name, card := range cards {
				m.focus, m.mem.focus = focusList, memFocusList
				for _, line := range card(true) {
					if !strings.HasPrefix(ansi.Strip(line), "▌ ") || !strings.Contains(line, fill(p.selection)) {
						t.Errorf("%s %s: card in the active list is %q", theme, name, line)
					}
				}
				m.focus, m.mem.focus = focusOverview, memFocusDetail
				for _, line := range card(true) {
					if !strings.HasPrefix(ansi.Strip(line), "│ ") || lipgloss.Width(line) != 50 ||
						!strings.Contains(line, fill(p.raised)) || strings.Contains(line, fill(p.selection)) {
						t.Errorf("%s %s: card beside the active pane is %q", theme, name, line)
					}
				}
				for _, line := range card(false) {
					if !strings.HasPrefix(ansi.Strip(line), "  ") {
						t.Errorf("%s %s: another card is marked: %q", theme, name, line)
					}
				}
			}
		}
	}
	m.noColor, m.ascii = true, true
	for name, card := range cards {
		m.focus, m.mem.focus = focusList, memFocusList
		if got := ansi.Strip(card(true)[0]); !strings.HasPrefix(got, "| ") {
			t.Errorf("%s: ASCII marker in the active list: %q", name, got)
		}
		m.focus, m.mem.focus = focusOverview, memFocusDetail
		if got := ansi.Strip(card(true)[0]); !strings.HasPrefix(got, ": ") {
			t.Errorf("%s: ASCII marker beside the active pane: %q", name, got)
		}
	}
}

// longMemories gives every memory enough text to scroll.
func longMemories(cat *memory.Catalog) {
	for i := range cat.Entries {
		body := strings.Repeat("\n\nAnother paragraph about the workers.", 60)
		cat.Entries[i].Text += body
		cat.Entries[i].RawText += body
	}
}

// readingMemory opens a memory in the detail, scrolled down.
func readingMemory(t *testing.T, width int, id string) *appModel {
	t.Helper()
	m, loader := memTestModel(t)
	longMemories(loader.cat)
	m.width = width
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, id)
	send(m, "enter")
	for range 7 {
		send(m, "j")
	}
	m.View()
	assertReading(t, m, "before", id, 7)
	return m
}

func assertReading(t *testing.T, m *appModel, when, id string, scroll int) {
	t.Helper()
	m.View()
	e, _ := m.mem.selectedEntry()
	if e.ID != id || !m.mem.detailActive() || m.mem.detailOpen == m.isWide() || m.mem.detailScroll != scroll {
		t.Fatalf("%s: showing %s, detail active %v, open %v, scrolled to %d; want %s at %d",
			when, e.ID, m.mem.detailActive(), m.mem.detailOpen, m.mem.detailScroll, id, scroll)
	}
}

func assertListActive(t *testing.T, m *appModel, when string) {
	t.Helper()
	m.View()
	if m.mem.detailActive() || m.mem.detailOpen {
		t.Fatalf("%s: the list is not active", when)
	}
}

func TestMemoryInputMakesTheListActive(t *testing.T) {
	for _, width := range []int{120, 80} {
		for _, input := range []string{"/", "s"} {
			name := fmt.Sprintf("%q at %d columns", input, width)
			m := readingMemory(t, width, "e-note")
			send(m, input)
			assertListActive(t, m, name)
			typeText(m, "caching")
			assertListActive(t, m, name+", typing")
			send(m, "esc")
			assertReading(t, m, name+", Esc", "e-note", 7)

			send(m, input)
			typeText(m, "caching")
			send(m, "enter")
			assertListActive(t, m, name+", Enter")
			if e, _ := m.mem.selectedEntry(); e.ID != "e-cons" {
				t.Errorf("%s, Enter: selected %s", name, e.ID)
			}

			// From the list, Esc stays there.
			send(m, input)
			send(m, "esc")
			assertListActive(t, m, name+", Esc in the list")
		}
	}
}

func TestMemoryInputKeepsTheMatch(t *testing.T) {
	m, loader := memTestModel(t)
	longMemories(loader.cat)
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "workers")
	send(m, "enter")
	for range 9 {
		send(m, "n")
	}
	m.View()
	line, scroll, notice := m.mem.activeLine, m.mem.detailScroll, m.mem.notice
	e, _ := m.mem.selectedEntry()
	if line == 0 || scroll == 0 || notice == "" {
		t.Fatalf("no match to return to: line %d, scroll %d, notice %q", line, scroll, notice)
	}
	send(m, "/")
	typeText(m, "zzz")
	send(m, "esc")
	assertReading(t, m, "Esc", e.ID, scroll)
	if m.mem.activeLine != line || m.mem.notice != notice {
		t.Errorf("match is at line %d with %q, want %d with %q", m.mem.activeLine, m.mem.notice, line, notice)
	}
}

func TestMemoryInputCancelledAfterChanges(t *testing.T) {
	// The terminal crossed the two-pane limit while typing.
	m := readingMemory(t, 120, "e-note")
	send(m, "/")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	assertListActive(t, m, "narrow while typing")
	send(m, "esc")
	assertReading(t, m, "Esc when narrow", "e-note", 7)

	// The memory went away while typing.
	m = readingMemory(t, 120, "e-note")
	send(m, "/")
	typeText(m, "caching")
	gone := *m.mem.catalog
	gone.Entries = nil
	for _, e := range m.mem.catalog.Entries {
		if e.ID != "e-note" {
			gone.Entries = append(gone.Entries, e)
		}
	}
	m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: &gone})
	send(m, "esc")
	assertListActive(t, m, "Esc after the memory went away")
	if m.mem.notice != memoryGone {
		t.Errorf("notice after the memory went away is %q", m.mem.notice)
	}

	// Its text changed while typing: it opens at the top.
	m = readingMemory(t, 120, "e-note")
	send(m, "/")
	typeText(m, "caching")
	changed := *m.mem.catalog
	changed.Entries = append([]memory.Entry{}, changed.Entries...)
	for i := range changed.Entries {
		changed.Entries[i].Text = "New first line\n\n" + changed.Entries[i].Text
	}
	m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: &changed})
	send(m, "esc")
	assertReading(t, m, "Esc after the text changed", "e-note", 0)
}

func TestScopeKeysWhileReadingAMemory(t *testing.T) {
	choose := func(option string) func(*testing.T, *appModel) {
		return func(t *testing.T, m *appModel) {
			t.Helper()
			for i, o := range m.selectorOptions() {
				if strings.HasPrefix(o.label, option) || o.name == option {
					m.selCursor = i
					send(m, "enter")
					return
				}
			}
			t.Fatalf("no option %q", option)
		}
	}
	none := func(*testing.T, *appModel) {}
	for _, width := range []int{120, 80} {
		for _, tc := range []struct {
			name, key string
			choose    func(*testing.T, *appModel)
			listed    bool
		}{
			{"harness that has it", "h", choose("Claude Code"), true},
			{"another harness", "h", choose("Codex"), false},
			{"all projects", "p", choose("All projects"), true},
			{"another project", "p", choose("Unknown/global"), false},
			{"all categories", "a", none, true},
		} {
			m := readingMemory(t, width, "e-note")
			send(m, tc.key)
			tc.choose(t, m)
			name := fmt.Sprintf("%s at %d columns", tc.name, width)
			if tc.listed {
				assertReading(t, m, name, "e-note", 7)
				continue
			}
			assertListActive(t, m, name)
			if m.mem.sel != 0 || m.mem.detailScroll != 0 {
				t.Errorf("%s: selected %d, scrolled to %d", name, m.mem.sel, m.mem.detailScroll)
			}
		}
		m := readingMemory(t, width, "e-note")
		send(m, "a")
		send(m, "a") // Indexes and overviews
		assertListActive(t, m, "a category without it")
	}
}

func TestScopeKeysWhileReadingASearchMatch(t *testing.T) {
	m, loader := memTestModel(t)
	longMemories(loader.cat)
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "workers")
	send(m, "enter")
	selectMemoryForTest(t, m, "e-note")
	for range 9 {
		send(m, "n")
	}
	m.View()
	scroll, line := m.mem.detailScroll, m.mem.activeLine
	send(m, "a")
	assertReading(t, m, "a", "e-note", scroll)
	if m.mem.activeLine != line {
		t.Errorf("match is at line %d, want %d", m.mem.activeLine, line)
	}
}

func TestMemoriesHeaderDoesNotNameTheFocus(t *testing.T) {
	m := readingMemory(t, 120, "e-note")
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "Detail focused") {
		t.Error("the header still says Detail focused")
	}
}

// In the list, a change of scope starts at the top, as before.
func TestScopeKeysInTheListOfMemories(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note")
	send(m, "a")
	assertListActive(t, m, "a")
	if m.mem.sel != 0 {
		t.Errorf("selected entry %d, want the first", m.mem.sel)
	}
}
