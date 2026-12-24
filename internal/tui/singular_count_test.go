package tui

import (
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestCountsOfOneAreSingular(t *testing.T) {
	views := map[string]func() string{
		"1 session": func() string {
			m := testModel(t)
			m.sessions = []index.SessionRow{m.sessions[0]}
			return m.renderHeader(140)
		},
		"1 memory": func() string {
			m, _ := memTestModel(t)
			openMemoriesForTest(t, m)
			m.mem.filterText = m.mem.visibleEntries()[0].Title
			return m.memHeader(140)
		},
		"Indexed: 1 session ·": func() string {
			m := testModel(t)
			m.settings = &settingsState{mode: "list", settings: SettingsStatus{Indexed: 1}, items: []settingsItem{
				{kind: "root", label: "/logs", root: RootInfo{Sessions: 1}},
			}}
			return m.viewSettings(140, 40)
		},
	}
	for want, render := range views {
		got := render()
		if !strings.Contains(got, want) || strings.Contains(got, "1 sessions") {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}
