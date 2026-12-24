package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Every press must move the text until it reaches an edge, and the
// first press back must move it again.
func assertSheetScrolls(t *testing.T, m *appModel, what string) {
	t.Helper()
	walk := func(k string) (steps int) {
		for {
			before := m.View().Content
			send(m, k)
			if m.View().Content == before {
				return steps
			}
			if steps++; steps > 200 {
				t.Fatalf("%s: %s never stops", what, k)
			}
		}
	}
	down := walk("j")
	if down == 0 {
		t.Fatalf("%s: j does not move:\n%s", what, m.View().Content)
	}
	// Presses past the end, without a redraw between them.
	for range 20 {
		send(m, "j")
	}
	if up := walk("k"); up != down {
		t.Errorf("%s: %d steps down, %d up", what, down, up)
	}
}

func TestSheetScrollStopsAtItsContent(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 40, 12
	rows := fixtureSessions()[:1]
	rows[0].Purpose = strings.Repeat("a long purpose ", 12)
	m.sessions = rows
	send(m, "r")
	assertSheetScrolls(t, m, "sheet")
	m.sheetState = "failed"
	m.sheetScroll = 0
	assertSheetScrolls(t, m, "failed copy")

	// After growing and shrinking, the first press still moves.
	m.sheetState = ""
	for range 40 {
		send(m, "j")
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	before := m.View().Content
	send(m, "k")
	if m.View().Content == before {
		t.Error("k does not move after a resize")
	}
}

func TestCopyPreviewScrollStopsAtItsContent(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 40, 12
	var lines strings.Builder
	for i := range 40 {
		lines.WriteString("copied line " + itoa(i) + "\n")
	}
	text := lines.String()
	m.copyPreview, m.overlay = &copyItem{label: "Copy message", text: text, available: true}, overlayCopyPreview
	assertSheetScrolls(t, m, "preview")
	for range 60 {
		send(m, "j")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	before := m.View().Content
	send(m, "k")
	if m.View().Content == before {
		t.Error("k does not move after a resize")
	}
	// Another item starts at its own top.
	m.copyPreview, m.copyScroll = &copyItem{label: "Copy directory", text: "/fictional/other", available: true}, 0
	if !strings.Contains(m.View().Content, "/fictional/other") {
		t.Error("preview kept the earlier item's text")
	}
}

func BenchmarkCopyPreviewKey(b *testing.B) {
	m := testModel(&testing.T{})
	m.width, m.height = 100, 30
	text := strings.Repeat(strings.Repeat("copied words ", 20)+"\n", 2000)
	m.copyPreview, m.overlay = &copyItem{label: "Copy message", text: text, available: true}, overlayCopyPreview
	for b.Loop() {
		send(m, "j")
		m.View()
	}
}
