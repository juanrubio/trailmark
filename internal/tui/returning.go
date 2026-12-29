package tui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/launch"
)

const (
	watchEvery = time.Second
	// startPatience is how long a launch may take to start.
	startPatience = 30 * time.Second
	latestShown   = "Showing the latest session ordering."
)

// returningState is about agents Trailmark has opened. When one ends or
// the user leaves it, its session has probably changed.
type returningState struct {
	launches []watchedLaunch // still running, as far as is known
	opened   string          // the notice about the last one
	ticking  bool
	scanID   int    // the scan started on returning
	failed   string // the notice about an agent that did not run well
}

type watchedLaunch struct {
	path  string
	agent endedAgent // once it has ended
	since time.Time
}

// terminalBackMsg says that a program that had the terminal has ended.
type terminalBackMsg struct {
	err    error
	failed string // what to say about err
}

type launchTickMsg struct{}

type launchStatesMsg struct {
	states map[string]launch.State
	back   bool // asked because the terminal is back
}

func (m *appModel) watchLaunch(path string, agent endedAgent) tea.Cmd {
	if path == "" {
		return nil
	}
	m.returning.launches = append(m.returning.launches, watchedLaunch{path: path, agent: agent, since: m.now()})
	return m.launchTick()
}

// launchTick keeps one timer running while there is something to watch.
func (m *appModel) launchTick() tea.Cmd {
	if m.returning.ticking || len(m.returning.launches) == 0 {
		return nil
	}
	m.returning.ticking = true
	return tea.Tick(watchEvery, func(time.Time) tea.Msg { return launchTickMsg{} })
}

func (m *appModel) onLaunchTick() tea.Cmd {
	m.returning.ticking = false
	if len(m.returning.launches) == 0 {
		return nil
	}
	return m.askLaunches(false)
}

func (m *appModel) onTerminalBack(msg terminalBackMsg) tea.Cmd {
	switch {
	case errors.Is(msg.err, launch.ErrInterrupted):
		m.notice = msg.err.Error()
	case msg.err != nil:
		m.notice = oneLine(msg.failed + ": " + sentence(msg.err))
	}
	if msg.err != nil {
		m.returning.failed = m.notice
	}
	if m.tmux == nil {
		return m.askLaunches(true)
	}
	if msg.err != nil {
		m.tmux.notice, m.notice = m.notice, ""
	}
	return tea.Batch(m.askLaunches(true), m.listWindows())
}

func (m *appModel) askLaunches(back bool) tea.Cmd {
	op, launches := m.deps.opener, m.returning.launches
	return func() tea.Msg {
		states := make(map[string]launch.State, len(launches))
		for _, l := range launches {
			states[l.path] = op.state(l.path)
		}
		return launchStatesMsg{states: states, back: back}
	}
}

func (m *appModel) onLaunchStates(msg launchStatesMsg) tea.Cmd {
	scan := msg.back
	var still []watchedLaunch
	var ended []endedAgent
	for _, l := range m.returning.launches {
		state, asked := msg.states[l.path]
		switch {
		case asked && state == launch.Ended:
			scan = true
			ended = append(ended, l.agent)
			if m.notice == m.returning.opened {
				m.notice = "" // it is no longer open
			}
		case asked && state == launch.Waiting && m.now().Sub(l.since) > startPatience:
		default:
			still = append(still, l)
		}
	}
	m.returning.launches = still
	if !scan {
		return m.launchTick()
	}
	return tea.Batch(m.finishReviews(m.returnScan(), ended), m.launchTick())
}

// returnScan looks for what an agent has written. Results that are
// already waiting, or on their way, are from before that.
func (m *appModel) returnScan() tea.Cmd {
	cmd := m.rescanCmd(false)
	if cmd != nil {
		m.returning.scanID = m.scanSeq
	}
	return cmd
}

// keepWindow stops an automatic time window from changing until the
// function it returns is called.
func (m *appModel) keepWindow() func() {
	manual := m.manualWindow
	m.manualWindow = true
	return func() { m.manualWindow = manual }
}

// finishReturn applies the scan made on returning, unless the user has
// opened something over the list; then it waits as New activity.
func (m *appModel) finishReturn() {
	if !m.hasPending || m.overlay != overlayNone || m.search != nil || m.transcript != nil || m.memoriesOpen() || m.tmux != nil || m.settings != nil {
		return
	}
	before := m.notice
	m.applyPending()
	if before != "" || m.notice == latestShown {
		m.notice = before
	}
}
