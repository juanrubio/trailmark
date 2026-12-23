package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

// runMemoryCmds delivers a command's message, and whatever follows
// from it, to the model.
func runMemoryCmds(m *appModel, cmd tea.Cmd) {
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
}

func oneMemory(text string) *memory.Catalog {
	return &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-one", DocumentID: "d-one", Path: "/fake/memory/one.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "One note", StartLine: 1, EndLine: 1, Text: text, RawText: text,
	}}}
}

// openUnrendered opens Memories and returns the pending render
// command without running it.
func openUnrendered(t *testing.T, m *appModel) tea.Cmd {
	t.Helper()
	_, load := m.Update(key("m"))
	_, render := m.Update(load())
	return render
}

var lightBackground = color.White

func viewText(m *appModel) string { return ansi.Strip(m.View().Content) }

func TestMemoriesMarkdownRendersOffTheUpdatePath(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("Some **strong** words.")
	render := openUnrendered(t, m)
	if !strings.Contains(viewText(m), "**strong**") {
		t.Fatal("plain text must show until the rendering arrives")
	}
	if render == nil {
		t.Fatal("loading must start a render command")
	}
	runMemoryCmds(m, render)
	if view := viewText(m); strings.Contains(view, "**strong**") || !strings.Contains(view, "strong words") {
		t.Errorf("rendered Markdown must replace the plain text:\n%s", view)
	}
}

func TestMemoriesStaleRenderIsDropped(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("Old **wording**.")
	stale := openUnrendered(t, m)
	if stale == nil {
		t.Fatal("loading must start a render command")
	}
	old := stale()
	// The same entry changes on disk before the old result lands.
	loader.cat = oneMemory("New **phrasing**.")
	_, load := m.Update(key("R"))
	m.Update(load())
	_, next := m.Update(old)
	if view := viewText(m); strings.Contains(view, "wording") || !strings.Contains(view, "phrasing") {
		t.Fatalf("a result from the previous catalog was shown:\n%s", view)
	}
	runMemoryCmds(m, next)
	if view := viewText(m); strings.Contains(view, "**phrasing**") || !strings.Contains(view, "phrasing") {
		t.Errorf("the current entry must still be rendered:\n%s", view)
	}
}

func TestMemoriesRenderFollowsWidthAndTheme(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("Some **strong** words.")
	runMemoryCmds(m, openUnrendered(t, m))
	for name, msg := range map[string]tea.Msg{
		"width": tea.WindowSizeMsg{Width: 140, Height: 40},
		"theme": tea.BackgroundColorMsg{Color: lightBackground},
	} {
		_, cmd := m.Update(msg)
		if cmd == nil {
			t.Fatalf("a %s change must render again", name)
		}
		runMemoryCmds(m, cmd)
		if strings.Contains(viewText(m), "**strong**") {
			t.Errorf("after a %s change the note must be rendered", name)
		}
	}
}

func TestMemoriesLargeNoteStaysPlainWithNotice(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("Some **strong** words.\n" + strings.Repeat("filler line\n", 30000))
	if cmd := openUnrendered(t, m); cmd != nil {
		t.Fatal("a note above the limit must not be rendered")
	}
	view := viewText(m)
	for _, want := range []string{"**strong**", "larger than 256 KiB"} {
		if !strings.Contains(view, want) {
			t.Errorf("large note view missing %q", want)
		}
	}
}

// renderMemoryForTest runs the entry's rendering command and returns
// the lines the detail pane would then show.
func renderMemoryForTest(m *appModel, e memory.Entry, w int) []string {
	m.mem.renderPending = false
	runMemoryCmds(m, m.memRenderCmdFor(e.ID, e.Text, w))
	return m.memRenderedLines(e, w)
}

func TestMemoriesOneRenderAtATime(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("First **one**.")
	second := loader.cat.Entries[0]
	second.ID, second.Title, second.Text = "e-two", "Two note", "Second **two**."
	loader.cat.Entries = append(loader.cat.Entries, second)
	first := openUnrendered(t, m)
	if _, cmd := m.Update(key("j")); cmd != nil {
		t.Fatal("a second rendering must wait for the first")
	}
	_, next := m.Update(first())
	if next == nil {
		t.Fatal("the note selected meanwhile must be rendered next")
	}
	runMemoryCmds(m, next)
	if view := viewText(m); strings.Contains(view, "**two**") || !strings.Contains(view, "Second two") {
		t.Errorf("selected note not rendered:\n%s", view)
	}
}

func TestMemoriesLaidOutTextIsCachedWithinBounds(t *testing.T) {
	m, loader := memTestModel(t)
	loader.cat = oneMemory("alpha\nbeta")
	openMemoriesForTest(t, m)
	e := loader.cat.Entries[0]
	first := m.memRawLines(e, 60)
	if again := m.memRawLines(e, 60); &again[0] != &first[0] {
		t.Error("wrapped raw lines must be reused between frames")
	}
	for w := 20; w < 60; w++ {
		m.memRawLines(e, w)
		m.memRenderedLines(e, w)
		renderMemoryForTest(m, e, w)
	}
	for name, n := range map[string]int{"raw": len(m.mem.rawLines.values), "plain": len(m.mem.plain.values), "rendered": len(m.mem.rendered.values)} {
		if n > memCacheEntries {
			t.Errorf("%s cache holds %d entries, want at most %d", name, n, memCacheEntries)
		}
	}
}

func TestMemoriesScrollPositionSurvivesTheRendering(t *testing.T) {
	m, loader := memTestModel(t)
	// Plain text shows one line per source line; Markdown joins
	// these into paragraphs, so the rendered body is much shorter.
	var body strings.Builder
	for i := range 40 {
		fmt.Fprintf(&body, "marker%02d\nand\nmore\nwords\nhere\n\n", i)
	}
	loader.cat = oneMemory(body.String())
	render := openUnrendered(t, m)
	send(m, "tab")
	m.View()
	for m.mem.detailScroll < 120 {
		m.Update(key("j"))
		m.View()
	}
	w, _, _, _ := m.viewport()
	_, detailW := memSplit(w)
	top := func() string {
		view := ansi.Strip(m.memDetail(detailW-2, 10))
		_, after, _ := strings.Cut(view, "marker")
		return after[:2]
	}
	before := top()
	runMemoryCmds(m, render)
	got, _ := strconv.Atoi(top())
	want, _ := strconv.Atoi(before)
	if got < want-3 || got > want+3 {
		t.Errorf("reading position moved from marker %d to %d when the rendering arrived", want, got)
	}
}
