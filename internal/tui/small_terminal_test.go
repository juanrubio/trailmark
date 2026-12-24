package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestQuitAndNothingElseWorksWhenTooSmall(t *testing.T) {
	for _, size := range [][2]int{{39, 30}, {80, 11}, {30, 10}} {
		m := testModel(t)
		m.width, m.height = size[0], size[1]
		for _, k := range []string{"j", "p", "w", "/", ",", "m", "r", "?", "enter", "esc"} {
			if _, cmd := m.Update(key(k)); cmd != nil {
				t.Errorf("%v %q: ran a command", size, k)
			}
		}
		m.Update(tea.PasteMsg{Content: "pasted"})
		if m.sel != 0 || m.overlay != overlayNone || m.settings != nil || m.mem != nil || m.filterText != "" || m.focus != focusList {
			t.Errorf("%v: hidden state changed", size)
		}
		if view := m.View().Content; !strings.Contains(view, "q quit") {
			t.Errorf("%v: the quit key is cut off:\n%s", size, view)
		}
		_, cmd := m.Update(key("q"))
		if cmd == nil {
			t.Fatalf("%v: q did nothing", size)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%v: q did not quit", size)
		}
	}
}
