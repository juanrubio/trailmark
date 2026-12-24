package tui

import (
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestFilterEscRestoresTheSameSession(t *testing.T) {
	for name, change := range map[string]func(m *appModel){
		"removed above": func(m *appModel) { m.removeAbsentSessions(fixtureSessions()[1:]) },
		"added above": func(m *appModel) {
			rows := fixtureSessions()
			added := rows[0]
			added.SourcePath, added.ID, added.LastActivity = "/logs/new.jsonl", "new", at(15, 11)
			m.applySessions(append(rows[:0:0], append([]index.SessionRow{added}, rows...)...))
		},
	} {
		m := testModel(t)
		send(m, "j")
		send(m, "j")
		want, _ := m.selected()
		send(m, "/")
		change(m)
		send(m, "esc")
		if got, _ := m.selected(); got.row.SourcePath != want.row.SourcePath {
			t.Errorf("%s: selected %s, want %s", name, got.row.SourcePath, want.row.SourcePath)
		}
	}
	// Gone altogether: the old position is used.
	m := testModel(t)
	send(m, "j")
	gone, _ := m.selected()
	send(m, "/")
	var rest []index.SessionRow
	for _, row := range fixtureSessions() {
		if row.SourcePath != gone.row.SourcePath {
			rest = append(rest, row)
		}
	}
	m.removeAbsentSessions(rest)
	send(m, "esc")
	if m.sel != 1 {
		t.Errorf("position not kept: %d", m.sel)
	}
}
