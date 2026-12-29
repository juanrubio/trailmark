package tui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func oneMemory(text string) *memory.Catalog {
	return &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-one", DocumentID: "d-one", Path: "/fake/memory/one.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "One note", StartLine: 1, EndLine: 1, Text: text, RawText: text,
	}}}
}

var lightBackground = color.White

func viewText(m *appModel) string { return ansi.Strip(m.View().Content) }

// withMemory opens Memories on one note.
func withMemory(t *testing.T, text string) (*appModel, *memLoader) {
	t.Helper()
	m, loader := memTestModel(t)
	loader.cat = oneMemory(text)
	openMemoriesForTest(t, m)
	return m, loader
}

// noteLines are the rows of a note's text as the detail pane shows
// them, styles included.
func noteLines(m *appModel, e memory.Entry, w int) []string {
	var lines []string
	for _, l := range m.memBodyLines(e, w) {
		lines = append(lines, m.paintMemLine(l))
	}
	return lines
}

func TestMemoriesNoteIsFormattedAtOnce(t *testing.T) {
	m, loader := withMemory(t, "Some **strong** words\nand more.\n\n- one\n- two")
	view := viewText(m)
	for _, want := range []string{"Some strong words and more.", "• one", "Formatted · v shows the source"} {
		if !strings.Contains(view, want) {
			t.Errorf("missing %q:\n%s", want, view)
		}
	}
	for name, msg := range map[string]tea.Msg{
		"width": tea.WindowSizeMsg{Width: 140, Height: 40},
		"theme": tea.BackgroundColorMsg{Color: lightBackground},
	} {
		m.Update(msg)
		if !strings.Contains(viewText(m), "Some strong words") {
			t.Errorf("not formatted after a change of %s", name)
		}
	}
	loader.cat = oneMemory("New **phrasing**.")
	_, load := m.Update(key("R"))
	m.Update(load())
	if view := viewText(m); strings.Contains(view, "strong") || !strings.Contains(view, "New phrasing.") {
		t.Errorf("a refresh must show the new text:\n%s", view)
	}
}

func TestMemoriesNoteKeepsItsMarksWithoutColor(t *testing.T) {
	for name, set := range map[string]func(*appModel){
		"no color": func(m *appModel) { m.noColor = true },
		"ascii":    func(m *appModel) { m.ascii = true },
	} {
		m, _ := withMemory(t, "# Title\n\nSome **strong** words.\n\n- one")
		set(m)
		view := viewText(m)
		for _, want := range []string{"# Title", "Some **strong** words.", "- one"} {
			if !strings.Contains(view, want) {
				t.Errorf("%s: missing %q:\n%s", name, want, view)
			}
		}
	}
}

func TestMemoriesSaysWhyANoteIsNotFormatted(t *testing.T) {
	for want, text := range map[string]string{
		"Not formatted: too large": "Some **strong** words.\n" + strings.Repeat("filler line\n", 30000),
		"Not formatted: too slow":  "Some **strong** words.\n\n" + strings.Repeat("[a](", 8000),
	} {
		m, _ := withMemory(t, text)
		view := strings.Join(strings.Fields(viewText(m)), " ")
		if !strings.Contains(view, "**strong**") || !strings.Contains(view, want) {
			t.Errorf("the source and %q must be shown:\n%s", want, viewText(m))
		}
	}
}

func TestMemoriesLinksCanBeOpened(t *testing.T) {
	m, _ := withMemory(t, "x")
	body := func(text string) string {
		return strings.Join(noteLines(m, memory.Entry{ID: text, Text: text, RawText: text}, 120), "\n")
	}
	for _, text := range []string{"[docs](https://example.invalid/?a=1&b=2)", "See <https://example.invalid/?a=1&b=2> now"} {
		if got := body(text); !strings.Contains(got, "\x1b]8;;https://example.invalid/?a=1&b=2") || strings.Contains(got, "&amp;") {
			t.Errorf("no link to the address as it is written: %q", got)
		}
	}
	for _, text := range []string{"[a](file:///etc/passwd)", "[a](notes.md)"} {
		if got := body(text); strings.Contains(got, "\x1b]8") {
			t.Errorf("%s can be opened: %q", text, got)
		}
	}
}

func TestMemoriesSwitchingViewsKeepsThePlace(t *testing.T) {
	var body strings.Builder
	for i := range 60 {
		fmt.Fprintf(&body, "marker%02d\nand\nmore\nwords\n\n", i)
	}
	m, loader := withMemory(t, "")
	e := loader.cat.Entries[0]
	e.Text = body.String()
	e.RawText = "---\nname: one\ntype: note\n---\n" + e.Text
	e.TextLine, e.EndLine = 5, 304
	loader.cat.Entries[0] = e
	_, load := m.Update(key("R"))
	m.Update(load())
	send(m, "tab")
	m.View()
	for range 60 {
		m.Update(key("j"))
		m.View()
	}
	top := func() string {
		view := ansi.Strip(m.memDetail(m.memDetailWidth(), 5))
		_, after, _ := strings.Cut(view, "marker")
		return (after + "  ")[:2]
	}
	before := top()
	for i := range 4 {
		send(m, "v")
		m.View()
		if got := top(); got != before {
			t.Fatalf("after %d switches marker %q is at the top, not %q", i+1, got, before)
		}
	}
	// At the top, both views show the details of the note.
	m.mem.detailScroll = 0
	send(m, "v")
	if view := viewText(m); m.mem.detailScroll != 0 || !strings.Contains(view, "Raw source · v shows it formatted") {
		t.Errorf("scrolled to %d:\n%s", m.mem.detailScroll, view)
	}
}

func TestMemoriesLaidOutTextIsCachedWithinBounds(t *testing.T) {
	m, loader := withMemory(t, "alpha\nbeta")
	e := loader.cat.Entries[0]
	first := m.memRawLines(e, 60)
	if again := m.memRawLines(e, 60); &again[0] != &first[0] {
		t.Error("wrapped raw lines must be reused between frames")
	}
	if m.memBody(e, 60) != m.memBody(e, 60) {
		t.Error("the formatted note must be reused between frames")
	}
	for w := 20; w < 60; w++ {
		m.memRawLines(e, w)
		m.memBody(e, w)
	}
	for name, n := range map[string]int{"raw": len(m.mem.rawLines.values), "formatted": len(m.mem.bodies.values)} {
		if n > memCacheEntries {
			t.Errorf("%s cache holds %d entries, want at most %d", name, n, memCacheEntries)
		}
	}
}
