package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/model"
)

func settingsModel(t *testing.T, w, h int) *appModel {
	t.Helper()
	m := testModel(t)
	m.width, m.height = w, h
	store := &fakeSettings{}
	for _, name := range []string{"one", "two", "three", "four", "five", "six"} {
		store.roots = append(store.roots, RootInfo{Provider: model.ProviderCodex, Path: "/fictional/" + name, Configured: true, State: "ok"})
	}
	m.deps.settings = store
	send(m, ",")
	return m
}

// screenWords is the frame's text without styling, padding or line breaks.
func screenWords(m *appModel) string {
	return strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
}

func TestSettingsConfirmationCanBeReadInFull(t *testing.T) {
	long := "/fictional/" + strings.Repeat("deeply-nested/", 20) + "root"
	for _, size := range [][2]int{{40, 12}, {80, 24}} {
		m := settingsModel(t, size[0], size[1])
		m.settings.items = []settingsItem{{kind: "root", root: RootInfo{Configured: true, Path: long}}}
		m.settings.cursor = 0
		send(m, "d")
		confirm := m.settings.confirm
		// Collect every word that appears while scrolling down.
		var seen strings.Builder
		for range 60 {
			view := ansi.Strip(m.View().Content)
			if !strings.Contains(view, "Confirm") || !strings.Contains(view, "Cancel") {
				t.Fatalf("%v: keys lost:\n%s", size, view)
			}
			seen.WriteString(strings.Join(strings.Fields(view), ""))
			send(m, "j")
		}
		// Wrapping may split the path anywhere, so compare without spaces.
		text := seen.String()
		for _, word := range strings.Fields(confirm) {
			if len(word) < 30 && !strings.Contains(text, word) {
				t.Errorf("%v: %q never shown", size, word)
			}
		}
		if !strings.Contains(text, "nested/root?") && !strings.Contains(text, "root?") {
			t.Errorf("%v: end of the path never shown", size)
		}
		// Scrolling back is immediate at the end.
		bottom := m.View().Content
		send(m, "k")
		if size[1] == 12 && m.View().Content == bottom {
			t.Errorf("%v: first k after the end did not move", size)
		}
	}
}

func TestSettingsPathInputShowsItsEnd(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}} {
		m := settingsModel(t, size[0], size[1])
		for _, open := range []string{"a", "x"} {
			send(m, open)
			m.insertText("/fictional/" + strings.Repeat("abcdefgh/", 12) + "the-end")
			view := ansi.Strip(m.View().Content)
			if !strings.Contains(view, "the-end_") {
				t.Errorf("%v %s: end of path or cursor missing:\n%s", size, open, view)
			}
			if !strings.Contains(view, "path") || !strings.Contains(view, "Save") {
				t.Errorf("%v %s: label or keys missing:\n%s", size, open, view)
			}
			send(m, "esc")
		}
	}
}

func TestSettingsStatusStaysVisible(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {120, 40}} {
		m := settingsModel(t, size[0], size[1])
		m.settings.status = `Failed: path must be absolute: "relative"`
		for range 3 {
			view := screenWords(m)
			if !strings.Contains(view, "must be absolute") || !strings.Contains(view, "relative") {
				t.Errorf("%v: error not visible:\n%s", size, ansi.Strip(m.View().Content))
			}
			if !strings.Contains(view, "Back") {
				t.Errorf("%v: keys missing:\n%s", size, ansi.Strip(m.View().Content))
			}
			send(m, "j")
		}
	}
}
