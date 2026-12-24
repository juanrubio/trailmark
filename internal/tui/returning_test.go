package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/launch"
)

// returningModel has opened a session, and its scans find a new one.
func returningModel(t *testing.T, state launch.State) (*appModel, *fakeOpener, *int) {
	t.Helper()
	m, f := openerModel(t, inHarbor)
	scans := new(int)
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) {
		*scans++
		return withNewSession(), nil, nil
	}
	f.states = map[string]launch.State{"/launches/1.launch": state}
	return m, f, scans
}

// openIt opens the selected session. Trailmark is still on the screen
// afterwards if nothing had to run in its terminal.
func openIt(t *testing.T, m *appModel, f *fakeOpener, run tea.ExecCommand) tea.Cmd {
	t.Helper()
	deliver(t, m, press(m, "r"))
	f.result = openResult{run: run, launch: "/launches/1.launch"}
	return deliver(t, m, press(m, "enter"))
}

// comeBack ends the program that had the terminal, and returns the scan
// this starts, and whatever else is still to happen.
func comeBack(t *testing.T, m *appModel, err error) []tea.Cmd {
	t.Helper()
	_, ask := m.Update(terminalBackMsg{err: err, failed: "It could not be shown"})
	next := deliver(t, m, ask)
	if next == nil {
		t.Fatal("no scan was started")
	}
	return parts(next)
}

func parts(cmd tea.Cmd) []tea.Cmd {
	if cmd == nil {
		return nil
	}
	// A batch only returns its commands; anything else is one command.
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			return batch
		}
		return []tea.Cmd{func() tea.Msg { return msg }}
	case <-time.After(watchEvery / 2):
		return []tea.Cmd{cmd} // it waits: a tick
	}
}

func TestReturningScansAndKeepsThePlace(t *testing.T) {
	for _, view := range []string{"list", "overview"} {
		m, f, scans := returningModel(t, launch.Ended)
		m.windowDays, m.manualWindow, m.filterText = 30, false, "investigat"
		m.sel = 1
		m.refreshDetail()
		if view == "overview" {
			send(m, "enter")
		}
		before, _ := m.selected()
		m.overviewScroll = 1
		press(m, "m") // Memories stays loaded after it is closed
		press(m, "m")
		// Waiting results do not stand in for the new scan.
		m.pending, m.hasPending = fixtureSessions()[:1], true
		if openIt(t, m, f, ran{}) == nil {
			t.Fatal("nothing runs")
		}
		cmds := comeBack(t, m, nil)
		if len(cmds) != 1 {
			t.Fatalf("%s: %d commands, want the scan only", view, len(cmds))
		}
		m.Update(cmds[0]())
		after, _ := m.selected()
		if *scans != 1 || m.hasPending || len(m.sessions) != len(withNewSession()) {
			t.Fatalf("%s: scans=%d pending=%v sessions=%d", view, *scans, m.hasPending, len(m.sessions))
		}
		if after.row.SourcePath != before.row.SourcePath || m.filterText != "investigat" || m.windowDays != 30 || m.manualWindow || m.overviewScroll != 1 {
			t.Errorf("%s: the place changed: %s, %q, %d days, manual %v, scroll %d", view, after.row.SourcePath, m.filterText, m.windowDays, m.manualWindow, m.overviewScroll)
		}
		if (m.focus == focusOverview) != (view == "overview") {
			t.Errorf("%s: focus moved", view)
		}
		if m.notice != "" {
			t.Errorf("%s: notice %q", view, m.notice)
		}
	}
}

func TestReturningDoesNotUseAnOlderScan(t *testing.T) {
	m, f, scans := returningModel(t, launch.Ended)
	older := pressR(m)
	m.refreshRequested = false
	openIt(t, m, f, ran{})
	scan := comeBack(t, m, nil)[0]
	first := older().(scanDoneMsg)
	first.sessions = fixtureSessions()[:2]
	m.Update(first)
	if len(m.sessions) != 2 { // removals apply at once, as always
		t.Fatalf("%d sessions", len(m.sessions))
	}
	m.Update(scan())
	if *scans != 2 || len(m.sessions) != len(withNewSession()) || m.hasPending {
		t.Errorf("scans=%d sessions=%d pending=%v", *scans, len(m.sessions), m.hasPending)
	}
}

// Only the scan made on returning may change the list by itself.
func TestAnotherScanStaysNewActivity(t *testing.T) {
	m, f, _ := returningModel(t, launch.Ended)
	older := pressR(m)
	m.refreshRequested = false
	openIt(t, m, f, ran{})
	scan := comeBack(t, m, nil)[0]
	m.Update(older())
	if !m.hasPending || len(m.sessions) != len(fixtureSessions()) {
		t.Errorf("the older scan changed the list: pending %v, %d sessions", m.hasPending, len(m.sessions))
	}
	m.Update(scan())
	if m.hasPending || len(m.sessions) != len(withNewSession()) {
		t.Errorf("the scan on returning did not: pending %v, %d sessions", m.hasPending, len(m.sessions))
	}
}

func TestReturningAfterAnInterruption(t *testing.T) {
	m, f, _ := returningModel(t, launch.Ended)
	openIt(t, m, f, ran{})
	scan := comeBack(t, m, launch.ErrInterrupted)[0]
	m.Update(scan())
	if m.notice != launch.ErrInterrupted.Error() {
		t.Errorf("notice %q, want nothing about not opening", m.notice)
	}
}

func TestReturningWaitsWhileSomethingIsOpen(t *testing.T) {
	for _, open := range []string{"t", "s", "m", ",", "p", "/", "?", "n", "x"} {
		m, f, _ := returningModel(t, launch.Ended)
		openIt(t, m, f, ran{})
		scan := comeBack(t, m, nil)[0]
		press(m, open)
		m.Update(scan())
		if !m.hasPending || len(m.sessions) != len(fixtureSessions()) {
			t.Errorf("%s: the list changed below it", open)
		}
	}
}

func TestReturningAfterAProblem(t *testing.T) {
	m, f, _ := returningModel(t, launch.Ended)
	openIt(t, m, f, ran{})
	scan := comeBack(t, m, errors.New("no \x1b[31mterminal"))[0]
	m.Update(scan())
	if m.notice != "It could not be shown: no terminal." {
		t.Errorf("notice %q", m.notice)
	}
	if view := m.View().Content; lipgloss.Height(view) != 40 || !strings.Contains(sheetText(m), "It could not be shown") {
		t.Errorf("view:\n%s", sheetText(m))
	}
}

func TestWatchingAnAgentThatKeepsRunning(t *testing.T) {
	m, f, scans := returningModel(t, launch.Active)
	deliver(t, m, press(m, "r"))
	f.result = openResult{launch: "/launches/1.launch", notice: "Opened."}
	next := parts(deliver(t, m, press(m, "enter")))
	if len(next) != 1 || *scans != 0 {
		t.Fatalf("%d commands, %d scans, want one tick", len(next), *scans)
	}
	for range 3 {
		_, ask := m.Update(launchTickMsg{})
		if next = parts(deliver(t, m, ask)); len(next) != 1 {
			t.Fatalf("%d commands, want one tick", len(next))
		}
	}
	if f.asked != 3 || *scans != 0 || m.notice != "Opened." {
		t.Errorf("asked %d times, %d scans, notice %q", f.asked, *scans, m.notice)
	}
	f.states["/launches/1.launch"] = launch.Ended
	_, ask := m.Update(launchTickMsg{})
	next = parts(deliver(t, m, ask))
	if len(next) != 1 {
		t.Fatalf("%d commands, want the scan only", len(next))
	}
	m.Update(next[0]())
	if *scans != 1 || len(m.sessions) != len(withNewSession()) || m.notice != "" {
		t.Errorf("%d scans, %d sessions, notice %q", *scans, len(m.sessions), m.notice)
	}
	if _, ask := m.Update(launchTickMsg{}); ask != nil {
		t.Error("it still asks")
	}
}

func TestOneTickForSeveralAgents(t *testing.T) {
	m, f, _ := returningModel(t, launch.Active)
	if len(parts(openIt(t, m, f, nil))) != 1 {
		t.Fatal("no tick")
	}
	deliver(t, m, press(m, "n"))
	f.result = openResult{launch: "/launches/2.launch"}
	f.states["/launches/2.launch"] = launch.Active
	if next := deliver(t, m, press(m, "enter")); next != nil {
		t.Error("a second tick was started")
	}
	f.states["/launches/1.launch"] = launch.Ended
	_, ask := m.Update(launchTickMsg{})
	if next := parts(deliver(t, m, ask)); len(next) != 2 {
		t.Errorf("%d commands, want a scan and a tick for the other", len(next))
	}
	if len(m.returning.launches) != 1 || m.returning.launches[0].path != "/launches/2.launch" {
		t.Errorf("watching %+v", m.returning.launches)
	}
}

func TestDetachingScansAndKeepsWatching(t *testing.T) {
	m, f, scans := returningModel(t, launch.Active)
	openIt(t, m, f, ran{})
	next := comeBack(t, m, nil)
	if len(next) != 1 {
		t.Fatalf("%d commands, want the scan: the tick from opening is still to come", len(next))
	}
	m.Update(next[0]())
	if *scans != 1 || len(m.sessions) != len(withNewSession()) {
		t.Errorf("%d scans", *scans)
	}
	f.states["/launches/1.launch"] = launch.Ended
	_, ask := m.Update(launchTickMsg{})
	if next := parts(deliver(t, m, ask)); len(next) != 1 {
		t.Errorf("%d commands, want another scan when the agent ends", len(next))
	}
}

func TestALaunchThatNeverStartsIsForgotten(t *testing.T) {
	m, f, scans := returningModel(t, launch.Waiting)
	start := m.now()
	now := start
	m.now = func() time.Time { return now }
	openIt(t, m, f, nil)
	for _, after := range []time.Duration{time.Second, 29 * time.Second} {
		now = start.Add(after)
		_, ask := m.Update(launchTickMsg{})
		if len(parts(deliver(t, m, ask))) != 1 {
			t.Fatalf("it stopped asking after %v", after)
		}
	}
	now = start.Add(31 * time.Second)
	_, ask := m.Update(launchTickMsg{})
	if next := deliver(t, m, ask); next != nil || len(m.returning.launches) != 0 || *scans != 0 {
		t.Errorf("still watching %+v, %d scans", m.returning.launches, *scans)
	}
}
