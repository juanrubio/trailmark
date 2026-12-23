package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// pasteInputs opens each text input and reads back its contents.
var pasteInputs = []struct {
	name  string
	open  func(m *appModel)
	value func(m *appModel) string
}{
	{"list filter", func(m *appModel) { send(m, "/") }, func(m *appModel) string { return m.filterText }},
	{"content search", func(m *appModel) { send(m, "s") }, func(m *appModel) string { return m.search.query }},
	{"transcript search", func(m *appModel) { send(m, "t"); send(m, "/") }, func(m *appModel) string { return m.transcript.query }},
	{"overview find", func(m *appModel) { send(m, "enter"); send(m, "/") }, func(m *appModel) string { return m.overviewFind.draft }},
	{"settings root", func(m *appModel) { send(m, ","); send(m, "a") }, func(m *appModel) string { return m.settings.input }},
	{"settings exclusion", func(m *appModel) { send(m, ","); send(m, "x") }, func(m *appModel) string { return m.settings.input }},
	{"memory filter", func(m *appModel) { send(m, "m"); send(m, "/") }, func(m *appModel) string { return m.mem.filterText }},
	{"memory search", func(m *appModel) { send(m, "m"); send(m, "s") }, func(m *appModel) string { return m.mem.searchQuery }},
}

func TestPasteReachesEveryInput(t *testing.T) {
	const pasted = "a\r\nb\rc\nd\te\u2028f\x1b[31mg\x1b[0m\x07\x00\x7f\u0085h é"
	const want = "xa b c d e fgh é"
	for _, input := range pasteInputs {
		m := testModel(t)
		input.open(m)
		send(m, "x")
		m.Update(tea.PasteMsg{Content: pasted})
		if got := input.value(m); got != want {
			t.Errorf("%s = %q, want %q", input.name, got, want)
		}
	}
}

func TestPasteUpdatesLiveFilterResults(t *testing.T) {
	m := testModel(t)
	m.sel = 2
	send(m, "/")
	m.Update(tea.PasteMsg{Content: "deployment"})
	if c, ok := m.selected(); !ok || m.sel != 0 || c.row.ID != "b1" || m.detailFor != c.row.SourcePath {
		t.Fatalf("paste did not refresh the filtered selection: sel=%d detail=%q", m.sel, m.detailFor)
	}
}

func TestPasteOutsideAnInputIsIgnored(t *testing.T) {
	for _, tc := range []struct {
		name string
		open []string
	}{
		{"list", nil},
		{"overview", []string{"enter"}},
		{"help", []string{"?"}},
		{"quit confirmation", []string{"q"}},
		{"time selector", []string{"w"}},
		{"settings list", []string{","}},
		{"memories", []string{"m"}},
		{"transcript", []string{"t"}},
	} {
		m := testModel(t)
		for _, k := range tc.open {
			send(m, k)
		}
		before := m.View().Content
		// Every character is a shortcut somewhere.
		_, cmd := m.Update(tea.PasteMsg{Content: "qy/smR,?\n"})
		if cmd != nil || m.View().Content != before || m.filterText != "" {
			t.Errorf("%s reacted to a paste", tc.name)
		}
	}
}

func TestPasteTrimsSurroundingLineBreaks(t *testing.T) {
	m := testModel(t)
	send(m, "/")
	m.Update(tea.PasteMsg{Content: "\r\n\n deployment \r\n\u2028"})
	if m.filterText != " deployment " {
		t.Fatalf("filter = %q", m.filterText)
	}
	m = testModel(t)
	send(m, "/")
	m.Update(tea.PasteMsg{Content: "deployment\n"})
	if len(m.visibleSessions()) != 1 {
		t.Fatalf("copied line with a final newline matched %d sessions", len(m.visibleSessions()))
	}
}
