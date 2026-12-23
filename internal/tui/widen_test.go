package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/model"
)

// scopedModel hides every "infra" session: other project, other harness,
// and for one of them outside the time window.
func scopedModel(t *testing.T) *appModel {
	t.Helper()
	m := testModel(t)
	m.project, m.harness, m.windowDays = "/home/dev/repos/music-lab", model.ProviderClaudeCode, 7
	m.clampSelection()
	m.refreshDetail()
	return m
}

func TestFilterOffersToWidenScope(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {160, 42}} {
		for _, keep := range []bool{false, true} {
			m := scopedModel(t)
			m.width, m.height = size[0], size[1]
			send(m, "/")
			typeKeys(m, "infra")
			view := strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
			if !strings.Contains(view, "4 sessions match outside") || !strings.Contains(view, "Tab shows all 4") {
				t.Fatalf("%v: no offer:\n%s", size, ansi.Strip(m.View().Content))
			}
			if size[0] >= 80 {
				for _, want := range []string{"Filter: infra", "Project: music-lab", "Harness: Claude Code", "When: Last 7 days"} {
					if !strings.Contains(ansi.Strip(m.View().Content), want) {
						t.Errorf("%v: missing %q:\n%s", size, want, ansi.Strip(m.View().Content))
					}
				}
			}
			if keep { // the offer survives closing the input
				m.Update(key("enter"))
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			if m.project != "" || m.harness != "" || m.windowDays != 0 || m.filterText != "infra" {
				t.Fatalf("not widened: %q %q %d %q", m.project, m.harness, m.windowDays, m.filterText)
			}
			if n := len(m.visibleSessions()); n != 4 {
				t.Fatalf("promised 4, shows %d", n)
			}
			if _, ok := m.selected(); !ok || m.sel != 0 || m.detail == nil || m.focus != focusList {
				t.Fatalf("widening left no selection: sel=%d focus=%v", m.sel, m.focus)
			}
			// The widened scope is the user's choice and stays.
			m.chooseAutomaticWindow()
			m.applyLaunchProjectDefault()
			if m.project != "" || m.windowDays != 0 {
				t.Fatal("widened scope was overridden")
			}
		}
	}
}

func TestFilterWithNoMatchAnywhereHasNoOffer(t *testing.T) {
	m := scopedModel(t)
	send(m, "/")
	typeKeys(m, "nothing-like-this")
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "Tab shows") || !strings.Contains(view, "anywhere") {
		t.Fatalf("offer without matches:\n%s", view)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.project == "" || m.windowDays == 0 {
		t.Fatal("Tab widened with nothing to show")
	}
}

func TestTabInFilterWithResultsDoesNotWiden(t *testing.T) {
	m := scopedModel(t)
	send(m, "/")
	typeKeys(m, "deploy")
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.project != "/home/dev/repos/music-lab" || m.filterText != "deploy" || m.overlay != overlayFilter {
		t.Fatal("Tab changed a filter that has results")
	}
}
