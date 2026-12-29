package tui

import (
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
)

type openPhase int

const (
	openNotOffered openPhase = iota
	openChecking
	openReady
	openStarting
)

// sheetOpening is what the sheet knows about opening its command.
type sheetOpening struct {
	seq     int // of the check or start whose result is awaited
	phase   openPhase
	source  string // the session's source log
	request openRequest
	check   openCheck
	pressed string // the key that opens once the check has ended
	notice  string // why the last attempt opened nothing
	fork    bool   // a fork could be opened instead
}

// warned reports whether the sheet asks what to do about a conversation
// that is already open.
func (o sheetOpening) warned() bool {
	return o.phase == openReady && o.check.found.Open && !o.request.anyway
}

func (m *appModel) prepare(row index.SessionRow, action continuation.Action) continuation.Prepared {
	home := continuation.HomeEnv(action, row.Provider, row.Store, m.configuredRoots())
	prepared := continuation.Prepare(continuation.Request{
		Action: action, Capability: m.deps.caps[row.Provider], Provider: row.Provider,
		SessionID: row.ID, CWD: row.CWD, Purpose: row.Purpose, Home: home,
		Options: m.agentOptions()[row.Provider],
	})
	prepared = continuation.RestrictSubagent(prepared, row.ParentID)
	if prepared.Available {
		prepared.ConfigHome = home.ConfigHome
	}
	return prepared
}

// openSheet shows the sheet for the selected session, and starts to find
// out where its command would open.
func (m *appModel) openSheet(action continuation.Action) tea.Cmd {
	c, ok := m.selected()
	if !ok {
		return nil
	}
	prepared := m.prepare(c.row, action)
	m.sheet, m.sheetState, m.sheetScroll = &prepared, "", 0
	m.review = nil
	m.overlay = overlaySheet
	m.opening = sheetOpening{seq: m.opening.seq + 1, source: c.row.SourcePath}
	if m.deps.opener == nil || !prepared.Available {
		return nil
	}
	if prepared.OpenReason != "" {
		m.opening.phase, m.opening.check.reason = openReady, prepared.OpenReason
		return nil
	}
	w, h := m.terminalSize()
	m.opening.request = openRequest{prepared: prepared, store: c.row.Store, width: w, height: h}
	if action == continuation.Resume {
		fork := m.prepare(c.row, continuation.Fork)
		m.opening.fork = fork.Available
	}
	return m.checkOpening()
}

func (m *appModel) checkOpening() tea.Cmd {
	m.opening.phase = openChecking
	m.opening.seq++
	ctx, op, seq, request := m.ctx, m.deps.opener, m.opening.seq, m.opening.request
	return func() tea.Msg { return openCheckedMsg{seq: seq, check: op.check(ctx, request)} }
}

func (m *appModel) closeSheet() {
	if m.review != nil {
		m.review.stop()
	}
	m.overlay = overlayNone
	m.sheet, m.review = nil, nil
	m.opening = sheetOpening{seq: m.opening.seq + 1} // drops what is still to come
}

// closeSheetWithoutSession closes a sheet whose session a scan removed.
// While something is being opened, its result closes it.
func (m *appModel) closeSheetWithoutSession() {
	if m.overlay != overlaySheet || m.opening.source == "" || m.opening.phase == openStarting {
		return
	}
	for _, s := range m.sessions {
		if s.SourcePath == m.opening.source {
			return
		}
	}
	m.closeSheet()
	m.notice = "That session is no longer listed, so its sheet was closed."
}

func (m *appModel) onOpenChecked(msg openCheckedMsg) tea.Cmd {
	if msg.seq != m.opening.seq || m.opening.phase != openChecking {
		return nil
	}
	pressed := m.opening.pressed
	m.opening.phase, m.opening.check, m.opening.pressed = openReady, msg.check, ""
	if pressed == "" || m.opening.warned() {
		return nil // the key was pressed before the warning was shown
	}
	return m.openFromSheet(pressed)
}

// openFromSheet does what Enter and o offer.
func (m *appModel) openFromSheet(key string) tea.Cmd {
	o := &m.opening
	if o.phase == openChecking {
		o.pressed = key
		return nil
	}
	if o.phase != openReady || o.check.reason != "" {
		return nil
	}
	ctx, op, request, check := m.ctx, m.deps.opener, o.request, o.check
	open := func(where openWhere) openResult {
		if request.before != nil {
			if err := request.before(); err != nil {
				return openResult{err: err}
			}
		}
		return op.open(ctx, request, check, where)
	}
	var start func() openResult
	switch {
	case o.warned():
		if key != "enter" || check.at == nil {
			return nil
		}
		start = func() openResult { return op.show(ctx, check.at.Window) }
	case key == "enter" && check.tmux:
		start = func() openResult { return open(openTmux) }
	default:
		start = func() openResult { return open(openHere) }
	}
	o.phase, o.notice = openStarting, ""
	o.seq++
	seq := o.seq
	return func() tea.Msg { return openedMsg{seq: seq, result: start()} }
}

func (m *appModel) onOpened(msg openedMsg) tea.Cmd {
	if msg.seq != m.opening.seq {
		return nil
	}
	r := msg.result
	m.opening.phase = openReady
	switch {
	case r.changed != nil:
		m.opening.check = *r.changed
		if r.changed.reason == "" && !m.opening.warned() { // those explain themselves
			m.opening.notice = "The tmux sessions have changed. Look again, and press Enter again."
		}
		return nil
	case errors.Is(r.err, errWindowGone):
		m.opening.notice = "That window has closed."
		return m.checkOpening()
	case r.err != nil:
		return m.sheetFailed(r.err, "Nothing was opened")
	}
	agent := endedAgent{dir: m.opening.request.prepared.TargetDir}
	if m.review != nil {
		agent.review = m.review.ready.agents[m.review.agent].folder
	}
	m.closeSheet()
	m.notice = oneLine(r.notice)
	m.returning.opened = m.notice
	watch := m.watchLaunch(r.launch, agent)
	return tea.Batch(m.runInTerminal(r), watch)
}

func (m *appModel) onSheetKey(s string) (tea.Model, tea.Cmd) {
	switch s {
	case "j", "down", "k", "up":
		scrollShown(s, &m.sheetScroll, func() { m.viewSheet(m.sheetSize()) })
	case "esc", "q":
		if m.opening.phase != openStarting {
			m.closeSheet()
		}
	case "enter", "o":
		return m, m.openFromSheet(s)
	case "tab", "shift+tab":
		if m.review != nil {
			return m, m.changeReviewAgent(map[string]int{"tab": 1, "shift+tab": -1}[s])
		}
	case "a":
		if m.review != nil {
			return m, m.readAllAgain()
		}
		if m.opening.warned() {
			m.opening.request.anyway = true
		}
	case "f":
		if m.opening.warned() && m.opening.fork {
			return m, m.openSheet(continuation.Fork)
		}
	case "c":
		if m.sheet != nil && m.sheet.Available && m.deps.copier != nil {
			return m, m.copySheet()
		}
	}
	return m, nil
}

// sheetSize is the space the sheet is drawn in: the whole view while
// its command is to be selected by hand, inside a panel otherwise.
func (m *appModel) sheetSize() (int, int) {
	w, h, _, _ := m.viewport()
	if selectableState(m.sheetState) {
		return w, h
	}
	return w - 4, h - 2
}

func (m *appModel) viewSheet(w, h int) string {
	if m.sheet == nil {
		return ""
	}
	p, selectable := m.sheet, selectableState(m.sheetState)
	// Commands with control characters are refused, so oneLine changes
	// nothing in one: what is shown is what is copied or run.
	command := wrap(oneLine(p.Command), w)
	if selectable {
		// One unbroken line: the terminal soft-wraps it without
		// inserting characters, so manual selection stays exact.
		command = []string{oneLine(p.Command)}
	}
	text := m.continuationLines
	if m.review != nil {
		text = m.reviewLines
	}
	lines, commandEnd := text(w, command)

	// The actions always fit. Notes give way to them, and leave a line
	// for the text above.
	actions := m.sheetActions(w)
	notes := m.sheetNotes(w)
	pinned := append(notes[:min(len(notes), max(0, h-2-len(actions)))], actions...)
	bodyH := max(1, h-len(pinned))
	if p.Available && !selectable && bodyH > 1 && scrollStart(len(lines), m.sheetScroll, bodyH)+bodyH < commandEnd {
		pinned = append([]string{m.styles().gold.Render("↓ More of the command is below.")}, pinned...)
		bodyH--
	}
	for i, line := range pinned {
		pinned[i] = truncate(line, w)
	}
	body := scrolledLines(lines, &m.sheetScroll, bodyH)
	if selectable {
		body = m.frame(body, w, bodyH)
	} else {
		body = fitPane(body, w, bodyH)
	}
	return body + "\n" + strings.Join(pinned, "\n")
}

// continuationLines is the text above the actions for a session, and
// where its command ends.
func (m *appModel) continuationLines(w int, command []string) (lines []string, commandEnd int) {
	p := m.sheet
	lines = []string{m.styles().heading.Render(p.Title), ""}
	if p.Purpose != "" {
		lines = append(lines, wrap(oneLine(p.Purpose), w)...)
	}
	lines = append(lines, "Provider: "+providerLabel(p.Provider), "", m.styles().heading.Render("Command"))
	if !p.Available {
		command = wrap("Unavailable: "+oneLine(p.Reason), w)
	}
	lines = append(lines, command...)
	commandEnd = len(lines)
	lines = append(lines, "", m.styles().heading.Render("What happens"))
	lines = append(lines, wrap(p.History, w)...)
	lines = append(lines, "", m.styles().heading.Render("Target directory"))
	target := p.TargetDir
	if target == "" {
		target = "unavailable"
	}
	lines = append(lines, wrap(oneLine(target), w)...)
	if p.ConfigHome != "" {
		lines = append(lines, "")
		lines = append(lines, wrap("This command uses the settings, hooks and MCP servers in "+oneLine(p.ConfigHome), w)...)
	}
	return lines, commandEnd
}

// sheetNotes are the lines above the actions, the latest news first.
func (m *appModel) sheetNotes(w int) []string {
	var notes []string
	add := func(text string, style interface{ Render(...string) string }) {
		for _, line := range wrap(oneLine(text), w) {
			notes = append(notes, style.Render(line))
		}
	}
	switch {
	case m.sheetState == "copying":
		add("Copying…", m.styles().muted)
	case m.sheetState == copyCopied:
		add("Command copied to the clipboard.", m.styles().accent)
	case selectableState(m.sheetState):
		notes = append(notes, wrap(copyStatus(m.sheetState), w)...)
	}
	o := m.opening
	if m.review != nil && !m.review.reading && m.review.notice != "" {
		add(m.review.notice, m.styles().gold)
	}
	if o.notice != "" {
		add(o.notice, m.styles().gold)
	}
	if o.phase == openNotOffered {
		return notes
	}
	switch check := o.check; {
	case check.reason != "":
		add("Trailmark cannot open this command: "+check.reason, m.styles().gold)
	case check.found.Open && check.at != nil:
		add("This conversation is already open in tmux session \""+check.at.SessionName+"\", window "+itoa(check.at.WindowIndex)+".", m.styles().gold)
	case check.found.Open:
		add("This conversation is already open in another terminal.", m.styles().gold)
	case check.found.Maybe:
		add(providerLabel(m.sheet.Provider)+" is running in this folder; it may have this conversation open.", m.styles().muted)
	}
	if o.check.tmuxReason != "" {
		add(o.check.tmuxReason, m.styles().muted)
	}
	return notes
}

func (m *appModel) sheetActions(w int) []string {
	var lines []string
	hints := []string{"c", "Copy command", "Esc", "Back"}
	if m.sheet == nil || !m.sheet.Available {
		hints = hints[2:]
	}
	if m.review != nil && m.review.offersAll() {
		hints = append([]string{"a", "Read everything again"}, hints...)
	}
	enter := func(label string) {
		for i, line := range wrap("Enter "+label, w) {
			if rest, ok := strings.CutPrefix(line, "Enter "); ok && i == 0 {
				lines = append(lines, m.shortcutHints("", "Enter", rest))
				continue
			}
			lines = append(lines, m.styles().muted.Render(line))
		}
	}
	here := []string{"o", "Open in this terminal"}
	switch o := m.opening; {
	case o.phase == openNotOffered || o.check.reason != "":
	case o.phase == openStarting:
		return []string{m.styles().muted.Render("Opening…")}
	case o.phase == openChecking && o.pressed != "":
		lines = append(lines, m.styles().muted.Render("Opening after a check…"))
	case o.phase == openChecking:
		enter("Open  Checking where…")
		hints = append(here, hints...)
	case o.warned():
		if o.check.at != nil {
			enter("Go to it")
		}
		first := []string{"a", "Open anyway"}
		if o.fork {
			first = append([]string{"f", "Fork it instead"}, first...)
		}
		hints = append(first, hints...)
	case o.check.tmux:
		kind := "(new window)"
		if o.check.dest.SessionID == "" {
			kind = "(new session)"
		}
		enter("Open in tmux session \"" + truncate(oneLine(o.check.dest.Name), max(8, w-10)) + "\" " + kind)
		hints = append(here, hints...)
	default:
		enter("Open in this terminal")
	}
	keys := m.hintLines(w, hints...)
	esc := len(hints) - 2
	if more := m.hintLines(w, slices.Insert(slices.Clone(hints), esc, "↑↓/jk", "Scroll")...); len(more) == len(keys) {
		keys = more
	}
	return append(lines, keys...)
}
