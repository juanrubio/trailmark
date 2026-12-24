package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux"
)

func pane(session, name string, window int, command string) tmuxPane {
	id := itoa(window)
	at := testNow.Add(-2 * 3600e9)
	return tmuxPane{Pane: tmux.Pane{
		Window: tmux.Window{SessionID: session, WindowID: "@" + session[1:] + id, PaneID: "%" + session[1:] + id}, SessionName: name, WindowIndex: window,
		PaneActive: true, WindowActive: window == 1, Command: command, Path: "/home/dev/projects/" + name, Activity: at,
	}}
}

func with(p tmuxPane, provider model.Provider, session string) tmuxPane {
	store := map[model.Provider]string{model.ProviderCodex: "/home/dev/.codex/sessions", model.ProviderClaudeCode: "/home/dev/.claude/projects/-work"}[provider]
	p.agent = &launch.Agent{PID: 7, Conversation: launch.Conversation{Provider: provider, Store: store, SessionID: session}}
	return p
}

func somePanes() []tmuxPane {
	ended := pane("$2", "atlas", 0, "ssh")
	ended.Dead, ended.Attached = true, 1
	return []tmuxPane{ended, pane("$1", "harbor", 0, "zsh"), with(pane("$1", "harbor", 1, "2.1.0"), model.ProviderCodex, "a1"), pane("$1", "harbor", 2, "npm")}
}

func tmuxModel(t *testing.T, panes []tmuxPane) (*appModel, *fakeOpener) {
	t.Helper()
	m, f := openerModel(t, inHarbor)
	f.panes = panes
	deliver(t, m, press(m, "x"))
	return m, f
}

func selectedWindow(t *testing.T, m *appModel) tmuxWindow {
	t.Helper()
	w, ok := m.tmux.selected()
	if !ok {
		t.Fatal("no window is selected")
	}
	return w
}

func TestTmuxScreen(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	f.panes = somePanes()
	list := press(m, "x")
	wantText(t, m, "Looking for tmux sessions", "Esc Back")
	deliver(t, m, list)
	wantText(t, m, "2 sessions", "atlas", "1 window", "0 ssh (ended)", "harbor", "3 windows", "0 zsh", "1 Codex", "2 npm",
		"Enter Attach", "/ Filter", "R Refresh", "Esc Back", "Attached yes", "!Conversation")
	press(m, "j")
	press(m, "j")
	wantText(t, m, "~/projects/harbor", "Conversation", oneLine(m.sessionTitle(t, "a1")), "Last active 2h ago", "Attached no")
	if len(f.stores) != 1 || !slices.ContainsFunc(f.stores[0], func(c launch.Conversation) bool { return c.Store == "/home/dev/.codex/sessions" }) {
		t.Errorf("stores = %+v", f.stores)
	}
	for i, a := range f.stores[0] {
		if slices.Contains(f.stores[0][i+1:], a) {
			t.Errorf("%+v is listed twice", a)
		}
	}
	send(m, "esc")
	if m.tmux != nil {
		t.Error("Esc must close the screen")
	}
}

func (m *appModel) sessionTitle(t *testing.T, id string) string {
	t.Helper()
	for _, s := range m.sessions {
		if s.ID == id {
			return s.Purpose
		}
	}
	t.Fatalf("no session %s", id)
	return ""
}

func TestWindowLabels(t *testing.T) {
	second := func(p tmuxPane, id string) tmuxPane {
		p.PaneID, p.PaneActive = id, false
		return p
	}
	shell, agent := pane("$1", "s", 0, "zsh"), with(pane("$1", "s", 0, "node"), model.ProviderClaudeCode, "")
	dead := shell
	dead.Dead = true
	for name, tc := range map[string]struct {
		panes      []tmuxPane
		label, id  string
		more       int
		agentKnown bool
	}{
		"command":                  {[]tmuxPane{shell}, "zsh", "%10", 0, false},
		"agent":                    {[]tmuxPane{agent}, "Claude Code", "%10", 0, true},
		"agent by its name":        {[]tmuxPane{pane("$1", "s", 0, "codex")}, "Codex", "%10", 0, false},
		"active pane has it":       {[]tmuxPane{second(shell, "%8"), agent}, "Claude Code +1", "%10", 1, true},
		"another pane has it":      {[]tmuxPane{shell, second(agent, "%8")}, "Claude Code +1", "%10", 1, true},
		"another, by its name":     {[]tmuxPane{shell, second(pane("$1", "s", 0, "agy"), "%8")}, "Antigravity +1", "%10", 1, false},
		"no agent":                 {[]tmuxPane{second(pane("$1", "s", 0, "npm"), "%8"), shell}, "zsh +1", "%10", 1, false},
		"ended":                    {[]tmuxPane{dead}, "zsh (ended)", "%10", 0, false},
		"ended beside another":     {[]tmuxPane{second(dead, "%8"), agent}, "Claude Code +1", "%10", 1, true},
		"a command with an escape": {[]tmuxPane{pane("$1", "s", 0, "a\x1b[31mb")}, "ab", "%10", 0, false},
	} {
		got := groupWindows(tc.panes)
		if len(got) != 1 || got[0].text() != tc.label || got[0].target.PaneID != tc.id || (got[0].agent != nil) != tc.agentKnown {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A window that is in two sessions is two places.
	a, b := pane("$1", "s", 0, "zsh"), pane("$2", "t", 0, "zsh")
	b.WindowID, b.PaneID = a.WindowID, a.PaneID
	m, f := tmuxModel(t, []tmuxPane{a, b})
	press(m, "j")
	press(m, "R")
	m.Update(tmuxListedMsg{seq: m.tmux.seq, panes: f.panes})
	if len(m.tmux.windows) != 2 || selectedWindow(t, m).session != "t" {
		t.Errorf("windows %+v, selected %d", m.tmux.windows, m.tmux.sel)
	}
}

func TestTmuxScreenEnter(t *testing.T) {
	m, f := tmuxModel(t, somePanes())
	press(m, "j")
	press(m, "j")
	f.result = openResult{run: ran{}, failed: "It could not be shown"}
	show := press(m, "enter")
	for _, k := range []string{"enter", "esc", "j", "R"} {
		if press(m, k) != nil || m.tmux == nil {
			t.Fatalf("%s acted while a window was being shown", k)
		}
	}
	if next := deliver(t, m, show); next == nil || len(f.went) != 1 || f.went[0] != (tmux.Window{SessionID: "$1", WindowID: "@11", PaneID: "%11"}) {
		t.Fatalf("went to %+v", f.went)
	}
	// Detaching returns to this screen, which is read again.
	m.deps.rescan = nil
	f.panes = somePanes()[1:]
	_, back := m.Update(terminalBackMsg{})
	for _, cmd := range parts(back) {
		m.Update(cmd())
	}
	if m.tmux == nil || len(m.tmux.windows) != 3 || selectedWindow(t, m).target.WindowID != "@11" || m.tmux.notice != "" {
		t.Errorf("after returning: %+v", m.tmux)
	}
}

// Enter right after detaching is handled before the message that the
// terminal is back, which lists the windows again.
func TestListingAgainWhileAWindowIsShown(t *testing.T) {
	m, f := tmuxModel(t, somePanes())
	m.deps.rescan = nil
	f.result = openResult{run: ran{}, failed: "It could not be shown"}
	show := press(m, "enter")
	_, back := m.Update(terminalBackMsg{})
	for _, cmd := range parts(back) {
		m.Update(cmd())
	}
	if next := deliver(t, m, show); next == nil {
		t.Error("the window was not shown")
	}
	if press(m, "esc"); m.tmux != nil {
		t.Error("the screen does not listen to keys any more")
	}
}

func TestTmuxWindowThatHasGone(t *testing.T) {
	m, f := tmuxModel(t, somePanes())
	for range 9 {
		press(m, "j")
	}
	f.result = openResult{err: errWindowGone}
	show := press(m, "enter")
	f.panes = somePanes()[:3]
	deliver(t, m, deliver(t, m, show))
	if got := selectedWindow(t, m); got.target.WindowID != "@11" {
		t.Errorf("selected %+v, want the nearest", got)
	}
	wantText(t, m, "That window has closed. The nearest one is selected.")
	f.panes = nil
	deliver(t, m, press(m, "R"))
	wantText(t, m, "No tmux sessions. Open a conversation with r, f or n to start one.", "!Enter Attach")
	if press(m, "enter") != nil {
		t.Error("there is nothing to attach to")
	}

	m, f = tmuxModel(t, somePanes())
	f.result = openResult{err: errors.New("tmux \x1b[31msaid no")}
	deliver(t, m, press(m, "enter"))
	wantText(t, m, "tmux said no.")
}

func TestTmuxScreenDropsLateResults(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	f.panes = somePanes()
	first := press(m, "x")
	send(m, "esc")
	if deliverQuietly(m, first); m.tmux != nil {
		t.Fatal("a late result opened the screen")
	}
	second := press(m, "x")
	old := second().(tmuxListedMsg)
	f.panes = somePanes()[1:]
	third := press(m, "R")
	m.Update(old)
	if len(m.tmux.windows) != 0 {
		t.Error("an older result was used")
	}
	deliver(t, m, third)
	if len(m.tmux.windows) != 3 {
		t.Errorf("%d windows", len(m.tmux.windows))
	}
}

func deliverQuietly(m *appModel, cmd tea.Cmd) { m.Update(cmd()) }

func TestTmuxScreenWithoutTmux(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	f.listErr = tmux.ErrMissing
	deliver(t, m, press(m, "x"))
	wantText(t, m, "tmux is not installed, or not on your PATH.", "Esc Back", "!Enter")
	f.listErr = errors.New("odd \x1b[31manswer")
	deliver(t, m, press(m, "R"))
	wantText(t, m, "odd answer.")

	m = testModel(t)
	if press(m, "x") != nil || m.tmux != nil {
		t.Error("without a way to open, there is no screen")
	}
}

func TestTmuxScreenFilter(t *testing.T) {
	m, _ := tmuxModel(t, somePanes())
	press(m, "/")
	for _, r := range "harbor" {
		press(m, string(r))
	}
	wantText(t, m, "Filter: harbor", "3 windows", "!atlas")
	m.Update(tea.PasteMsg{Content: " codex\n"})
	wantText(t, m, "Codex", "!zsh")
	press(m, "enter")
	if got := selectedWindow(t, m); got.target.WindowID != "@11" {
		t.Errorf("selected %+v", got)
	}
	press(m, "/")
	press(m, "backspace")
	press(m, "esc")
	if m.tmux.filter != "harbor codex" {
		t.Errorf("filter %q, want the one before", m.tmux.filter)
	}
	send(m, "esc")
	if m.tmux == nil || m.tmux.filter != "" || selectedWindow(t, m).target.WindowID != "@11" {
		t.Error("the first Esc clears the filter and keeps the window")
	}
	press(m, "/")
	press(m, "q")
	press(m, "z")
	wantText(t, m, "No windows match")
	press(m, "enter")
	if press(m, "enter") != nil {
		t.Error("no window is selected")
	}
	send(m, "esc")
	send(m, "esc")
	if m.tmux != nil {
		t.Error("the second Esc leaves")
	}
}

func TestTmuxScreenFindsConversations(t *testing.T) {
	m, _ := tmuxModel(t, []tmuxPane{with(pane("$1", "a", 0, "x"), model.ProviderCodex, "not-indexed")})
	wantText(t, m, "Codex", "!Conversation")
	m, _ = tmuxModel(t, []tmuxPane{pane("$1", "a", 0, "zsh"), with(pane("$1", "a", 1, "x"), model.ProviderCodex, "a1")})
	press(m, "/")
	for _, r := range strings.ToLower(strings.Fields(m.sessionTitle(t, "a1"))[0]) {
		press(m, string(r))
	}
	if got := selectedWindow(t, m); got.target.WindowID != "@11" {
		t.Errorf("a conversation's name does not find it: %+v", got)
	}
}

func TestTmuxScreenReturnsWhereItWasOpened(t *testing.T) {
	m, _ := openerModel(t, inHarbor)
	send(m, "j")
	send(m, "enter")
	before, _ := m.selected()
	deliver(t, m, press(m, "x"))
	send(m, "?")
	wantText(t, m, "Attach to the window", "!Transcript at")
	send(m, "esc")
	send(m, "esc")
	after, _ := m.selected()
	if m.tmux != nil || m.focus != focusOverview || after.row.SourcePath != before.row.SourcePath {
		t.Error("Esc must return to the overview it was opened from")
	}
	send(m, "?")
	wantText(t, m, "m / x Memories / tmux sessions")
}

func TestTmuxScreenFitsEveryTerminal(t *testing.T) {
	long := somePanes()
	for i := range 30 {
		p := pane("$3", "a-session-with-quite-a-long-name-in-it-\x1b[31m", i, strings.Repeat("command", 9))
		p.Path = "/" + strings.Repeat("folder/", 30)
		long = append(long, p)
	}
	for _, size := range [][2]int{{40, 12}, {60, 16}, {80, 24}, {120, 40}} {
		for _, light := range []bool{false, true} {
			for name, panes := range map[string][]tmuxPane{"few": somePanes(), "many": long, "none": nil} {
				m, _ := openerModel(t, inHarbor)
				m.lightTheme = light
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				m.deps.opener.(*fakeOpener).panes = panes
				deliver(t, m, press(m, "x"))
				for range len(panes) + 1 {
					view := m.View().Content
					if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] || strings.Contains(view, "\x1b[31m") {
						t.Fatalf("%v %s: %dx%d", size, name, lipgloss.Width(view), lipgloss.Height(view))
					}
					if w, ok := m.tmux.selected(); ok && !selectionShown(m, w) {
						t.Fatalf("%v %s: window %d is not visible:\n%s", size, name, w.index, sheetText(m))
					}
					press(m, "j")
				}
				wantText(t, m, "Esc Back")
			}
		}
	}
}

func selectionShown(m *appModel, w tmuxWindow) bool {
	for line := range strings.Lines(ansi.Strip(m.View().Content)) {
		if at := strings.Index(line, strings.TrimSpace(m.selectionMarker())); at >= 0 && strings.HasPrefix(strings.TrimSpace(line[at+len(strings.TrimSpace(m.selectionMarker())):]), itoa(w.index)+" ") {
			return true
		}
	}
	return false
}
