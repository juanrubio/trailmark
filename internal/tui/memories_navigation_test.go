package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func navEntry(id, text string) memory.Entry {
	return memory.Entry{
		ID: id, DocumentID: id, Path: "/fake/memory/" + id + ".md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Note " + id, StartLine: 1, EndLine: strings.Count(text, "\n") + 1,
		Text: text, RawText: text,
	}
}

func searchFor(t *testing.T, m *appModel, query string) {
	t.Helper()
	send(m, "s")
	typeText(m, query)
	send(m, "enter")
}

// navModel opens Memories on the entries at the given width.
func navModel(t *testing.T, width int, entries ...memory.Entry) (*appModel, *memLoader) {
	t.Helper()
	m, loader := memTestModel(t)
	loader.cat = &memory.Catalog{Sources: []memory.SourceStatus{{State: "ok"}}, Entries: entries}
	m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	openMemoriesForTest(t, m)
	return m, loader
}

func detailText(m *appModel) string {
	return ansi.Strip(m.memDetail(m.memDetailWidth(), m.mem.detailHeight))
}

func TestMemoriesMatchRevealsTheWrappedRow(t *testing.T) {
	long := strings.Repeat("filler words here ", 600) + "needleword end"
	m, _ := navModel(t, 80, navEntry("a", long))
	searchFor(t, m, "needleword")
	send(m, "n")
	m.View()
	// The wrap may split the word over two rows.
	if view := viewText(m); !strings.Contains(strings.Join(strings.Fields(view), ""), "needleword") {
		t.Errorf("the match is off screen:\n%s", view)
	}
}

func TestMemoriesMatchStepsThroughEveryMatchingRow(t *testing.T) {
	gap := strings.Repeat("filler words here ", 100)
	text := "needleword one " + gap + "needleword two\nplain\nneedleword three needleword four"
	for _, width := range []int{80, 120} {
		m, _ := navModel(t, width, navEntry("a", text))
		searchFor(t, m, "needleword")
		for i, want := range []string{"needleword one", "needleword two", "needleword three", "needleword one"} {
			send(m, "n")
			m.View()
			if view := detailText(m); !strings.Contains(strings.Join(strings.Fields(view), " "), strings.Fields(want)[1]) {
				t.Errorf("width %d step %d: %q not on screen:\n%s", width, i, want, view)
			}
			number := []string{"1", "2", "3", "1"}[i]
			if !strings.HasPrefix(m.mem.notice, "Match "+number+" of 3 ") {
				t.Errorf("width %d step %d: notice = %q", width, i, m.mem.notice)
			}
		}
		send(m, "N")
		if !strings.HasPrefix(m.mem.notice, "Match 3 of 3 ") {
			t.Errorf("width %d: N notice = %q", width, m.mem.notice)
		}
	}
}

func TestMemoriesMatchStateResetsWithTheSelectedEntry(t *testing.T) {
	lines := "needleword\nneedleword\nneedleword"
	first, second := navEntry("a", lines), navEntry("b", lines)
	second.Provider = model.ProviderCodex
	for name, change := range map[string]func(m *appModel){
		"movement": func(m *appModel) { send(m, "esc"); send(m, "j") },
		"filter":   func(m *appModel) { send(m, "/"); typeText(m, "Note b"); send(m, "enter") },
		"harness":  func(m *appModel) { chooseOption(t, m, "h", "Codex (1)") },
		"refresh": func(m *appModel) {
			loader := &memory.Catalog{Entries: []memory.Entry{second}}
			m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: loader})
		},
	} {
		m, _ := navModel(t, 120, first, second)
		searchFor(t, m, "needleword")
		send(m, "n")
		send(m, "n")
		m.mem.detailScroll = 2
		change(m)
		if e, _ := m.mem.selectedEntry(); e.ID != "b" {
			t.Fatalf("%s: selected %q, want b", name, e.ID)
		}
		if m.mem.activeLine != 0 || m.mem.detailScroll != 0 {
			t.Errorf("%s: activeLine=%d detailScroll=%d, want a reset", name, m.mem.activeLine, m.mem.detailScroll)
		}
		if strings.HasPrefix(m.mem.notice, "Match ") {
			t.Errorf("%s: stale notice %q", name, m.mem.notice)
		}
		send(m, "n")
		if !strings.HasPrefix(m.mem.notice, "Match 1 of 3 ") {
			t.Errorf("%s: next n gave %q", name, m.mem.notice)
		}
	}
}

func TestMemoriesRefreshKeepsThePositionOfUnchangedContent(t *testing.T) {
	// Plain and rendered layouts of this text differ in length.
	text := strings.Repeat("needleword\nand\nmore\n\n", 40)
	m, loader := navModel(t, 120, navEntry("a", text))
	send(m, "tab")
	for range 30 {
		send(m, "j")
	}
	m.View()
	at := m.mem.detailScroll
	refresh := func() {
		_, load := m.Update(key("R"))
		_, render := m.Update(load())
		runMemoryCmds(m, render)
		m.View()
	}
	refresh()
	if m.mem.detailScroll != at {
		t.Errorf("unchanged content moved from %d to %d", at, m.mem.detailScroll)
	}
	loader.cat = &memory.Catalog{Sources: loader.cat.Sources, Entries: []memory.Entry{navEntry("a", text+"changed")}}
	refresh()
	if m.mem.detailScroll != 0 {
		t.Errorf("changed content must start at the top, got %d", m.mem.detailScroll)
	}
}

func TestMemoriesMatchNavigationWhileRenderingIsPending(t *testing.T) {
	m, loader := memTestModel(t)
	text := strings.Repeat("filler words here ", 600) + "needleword end"
	loader.cat = &memory.Catalog{Sources: []memory.SourceStatus{{State: "ok"}}, Entries: []memory.Entry{navEntry("a", text)}}
	render := openUnrendered(t, m)
	searchFor(t, m, "needleword")
	send(m, "n")
	m.View()
	at := m.mem.detailScroll
	runMemoryCmds(m, render)
	m.View()
	if m.mem.detailScroll != at || !strings.Contains(strings.Join(strings.Fields(detailText(m)), ""), "needleword") {
		t.Errorf("a late rendering moved the match: scroll %d then %d", at, m.mem.detailScroll)
	}
}
