package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux"
)

// tmuxPane is one pane and the agent that runs in it, if one does.
type tmuxPane struct {
	tmux.Pane
	agent *launch.Agent
}

// tmuxWindow is one row of the tmux screen. A window can be in several
// sessions, and is a row in each.
type tmuxWindow struct {
	target   tmux.Window // its current pane, which showing it leaves current
	session  string
	index    int
	label    string // what runs in it
	ended    bool
	others   []string // what runs in its other panes
	agent    *launch.Agent
	title    string // of its conversation, if that is in the index
	path     string
	activity time.Time
	attached int
}

func (w tmuxWindow) same(o tmuxWindow) bool {
	return w.target.SessionID == o.target.SessionID && w.target.WindowID == o.target.WindowID
}

func (w tmuxWindow) text() string {
	text := w.label
	if n := len(w.others); n > 0 {
		text += " +" + itoa(n)
	}
	if w.ended {
		text += " (ended)"
	}
	return text
}

// tmuxScreen lists what runs in tmux. It is read when it opens, on R
// and on return, never by polling.
type tmuxScreen struct {
	seq        int // of the listing that is awaited
	loading    bool
	showSeq    int  // of the window that is awaited
	showing    bool // it is about to take the terminal
	err        string
	windows    []tmuxWindow
	sel        int // among the visible ones
	filter     string
	filterPrev string
	selPrev    tmuxWindow
	filtering  bool
	notice     string
	height     int // of the list, for paging
}

type tmuxListedMsg struct {
	seq   int
	panes []tmuxPane
	err   error
}

type tmuxShownMsg struct {
	seq    int
	result openResult
}

func (m *appModel) openTmuxScreen() tea.Cmd {
	if m.deps.opener == nil {
		m.notice = "Trailmark cannot use tmux here."
		return nil
	}
	m.tmux = &tmuxScreen{}
	return m.listWindows()
}

func (m *appModel) listWindows() tea.Cmd {
	m.tmuxSeq++
	m.tmux.seq, m.tmux.loading = m.tmuxSeq, true
	seen := map[launch.Conversation]bool{}
	var stores []launch.Conversation
	for _, s := range m.sessions {
		if c := (launch.Conversation{Provider: s.Provider, Store: s.Store}); !seen[c] {
			seen[c] = true
			stores = append(stores, c)
		}
	}
	ctx, op, seq := m.ctx, m.deps.opener, m.tmux.seq
	return func() tea.Msg {
		panes, err := op.windows(ctx, stores)
		return tmuxListedMsg{seq: seq, panes: panes, err: err}
	}
}

func (m *appModel) onTmuxListed(msg tmuxListedMsg) {
	st := m.tmux
	if st == nil || msg.seq != st.seq {
		return
	}
	st.loading, st.err = false, ""
	if msg.err != nil {
		st.err, st.windows = sentence(msg.err), nil
		return
	}
	before, had := st.selected()
	st.windows = groupWindows(msg.panes)
	m.nameConversations(st.windows)
	if had && !st.choose(before) && len(st.visible()) > 0 {
		st.notice = "That window has closed. The nearest one is selected."
	}
}

// nameConversations looks up the titles of the conversations that are
// open and in the index.
func (m *appModel) nameConversations(windows []tmuxWindow) {
	for _, s := range m.sessions {
		for i, w := range windows {
			if w.agent != nil && w.title == "" && w.agent.Has(launch.Conversation{Provider: s.Provider, Store: s.Store, SessionID: s.ID}) {
				windows[i].title = purposeOrUnavailable(s)
			}
		}
	}
}

// groupWindows makes one row of the panes of each window. What it is
// called after is the current pane if that runs an agent, else the first
// one that does, else the current pane.
func groupWindows(panes []tmuxPane) []tmuxWindow {
	var out []tmuxWindow
	for len(panes) > 0 {
		first := panes[0]
		n := slices.IndexFunc(panes, func(p tmuxPane) bool { return p.SessionID != first.SessionID || p.WindowID != first.WindowID })
		if n < 0 {
			n = len(panes)
		}
		group := panes[:n]
		panes = panes[n:]
		current := max(0, slices.IndexFunc(group, func(p tmuxPane) bool { return p.PaneActive }))
		named := current
		if !group[current].runsAgent() {
			if i := slices.IndexFunc(group, tmuxPane.runsAgent); i >= 0 {
				named = i
			}
		}
		p := group[named]
		w := tmuxWindow{
			target: group[current].Window, session: p.SessionName, index: p.WindowIndex, label: p.label(), ended: p.Dead,
			agent: p.agent, path: p.Path, activity: p.Activity, attached: p.Attached,
		}
		for i, other := range group {
			if i != named {
				w.others = append(w.others, other.label())
			}
		}
		out = append(out, w)
	}
	return out
}

func (p tmuxPane) provider() (model.Provider, bool) {
	if p.agent != nil {
		return p.agent.Provider, true
	}
	provider, ok := map[string]model.Provider{"claude": model.ProviderClaudeCode, "codex": model.ProviderCodex, "agy": model.ProviderAgy}[p.Command]
	return provider, ok && !p.Dead
}

func (p tmuxPane) runsAgent() bool { _, ok := p.provider(); return ok }

func (p tmuxPane) label() string {
	if provider, ok := p.provider(); ok {
		return providerLabel(provider)
	}
	return oneLine(p.Command)
}

// visible are the windows that match the filter.
func (st *tmuxScreen) visible() []tmuxWindow {
	terms := strings.Fields(strings.ToLower(st.filter))
	if len(terms) == 0 {
		return st.windows
	}
	var out []tmuxWindow
	for _, w := range st.windows {
		name := strings.Join(append([]string{w.session, w.text(), w.title}, w.others...), " ")
		if matchesTerms(terms, name, projectName(w.path), w.path) {
			out = append(out, w)
		}
	}
	return out
}

func (st *tmuxScreen) selected() (tmuxWindow, bool) {
	list := st.visible()
	if st.sel < 0 || st.sel >= len(list) {
		return tmuxWindow{}, false
	}
	return list[st.sel], true
}

// choose selects a window again after the list has changed. Without it,
// the nearest one is selected.
func (st *tmuxScreen) choose(w tmuxWindow) bool {
	list := st.visible()
	if i := slices.IndexFunc(list, w.same); i >= 0 {
		st.sel = i
		return true
	}
	st.sel = max(0, min(st.sel, len(list)-1))
	return false
}

func (st *tmuxScreen) move(by int) {
	st.sel = max(0, min(st.sel+by, len(st.visible())-1))
}

func (m *appModel) onTmuxKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	st, s := m.tmux, msg.String()
	switch {
	case st.showing:
		return m, nil
	case st.filtering:
		return m.onTmuxFilterKey(msg)
	}
	st.notice = ""
	switch s {
	case "j", "down":
		st.move(1)
	case "k", "up":
		st.move(-1)
	case "pgdown":
		st.move(max(1, st.height-2))
	case "pgup":
		st.move(-max(1, st.height-2))
	case "enter":
		return m, m.showWindow()
	case "/":
		st.filterPrev, st.filtering = st.filter, true
		st.selPrev, _ = st.selected()
	case "R":
		return m, m.listWindows()
	case "?":
		m.openHelp()
	case "esc", "q", "x":
		if s == "esc" && st.filter != "" {
			w, _ := st.selected()
			st.filter = ""
			st.choose(w)
			return m, nil
		}
		m.tmux = nil
	}
	return m, nil
}

func (m *appModel) onTmuxFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	st := m.tmux
	switch msg.String() {
	case "enter":
		st.filtering = false
	case "esc":
		st.filter, st.filtering = st.filterPrev, false
		st.choose(st.selPrev)
	case "backspace":
		if trimLastRune(&st.filter) {
			st.sel = 0
		}
	default:
		m.insertText(msg.Text)
	}
	return m, nil
}

func (m *appModel) showWindow() tea.Cmd {
	st := m.tmux
	w, ok := st.selected()
	if !ok || st.loading {
		return nil
	}
	m.tmuxSeq++
	st.showSeq, st.showing = m.tmuxSeq, true
	ctx, op, seq := m.ctx, m.deps.opener, st.showSeq
	return func() tea.Msg { return tmuxShownMsg{seq: seq, result: op.show(ctx, w.target)} }
}

func (m *appModel) onTmuxShown(msg tmuxShownMsg) tea.Cmd {
	st := m.tmux
	if st == nil || msg.seq != st.showSeq {
		return nil
	}
	st.showing = false
	r := msg.result
	switch {
	case errors.Is(r.err, errWindowGone):
		return m.listWindows()
	case r.err != nil:
		st.notice = oneLine(sentence(r.err))
		return nil
	}
	st.notice = oneLine(r.notice)
	return m.runInTerminal(r)
}

// runInTerminal hands the terminal over, if the result needs it.
func (m *appModel) runInTerminal(r openResult) tea.Cmd {
	if r.run == nil {
		return nil
	}
	return tea.Exec(r.run, func(err error) tea.Msg { return terminalBackMsg{err: err, failed: r.failed} })
}
