package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

func (m *appModel) viewTmux(w, h int) string {
	header, footer := m.tmuxHeader(w), m.tmuxFooter(w)
	bodyH := max(1, h-lipgloss.Height(header)-lipgloss.Height(footer))
	var body string
	switch detail := m.tmuxSummary(w); {
	case m.isWide():
		listW, detailW := memSplit(w)
		list := fitPane(m.tmuxList(listW-2, bodyH, false), listW-2, bodyH)
		right := fitPane(m.tmuxDetail(detailW-2), detailW-2, bodyH)
		divider := m.styles().rule.Render(strings.TrimSuffix(strings.Repeat(" "+m.verticalRule()+" \n", bodyH), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Padding(0, 1).Render(list), divider, lipgloss.NewStyle().Padding(0, 1).Render(right))
	case len(detail) > 0 && bodyH >= 2*len(detail)+2:
		listH := bodyH - len(detail) - 1
		body = fitPane(m.tmuxList(w, listH, false), w, listH) + "\n" + m.rule(w) + "\n" + strings.Join(detail, "\n")
	default:
		body = fitPane(m.tmuxList(w, bodyH, true), w, bodyH)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m *appModel) tmuxHeader(w int) string {
	st := m.tmux
	sessions := map[string]bool{}
	for _, window := range st.visible() {
		sessions[window.target.SessionID] = true
	}
	left := m.styles().modeBadge.Render(" tmux ") + " " + counted(len(sessions), "session")
	if st.filter != "" {
		left += " · Filter: " + oneLine(st.filter)
	}
	raised := m.styles().raised.Width(w).Render(truncate(left, w))
	if !m.noColor {
		raised = m.restoreSurface(raised, m.palette().raised)
	}
	return raised + "\n" + m.styles().accent.Render(strings.Repeat(m.horizontalRule(), max(0, w)))
}

func counted(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return itoa(n) + " " + what
}

func (m *appModel) tmuxFooter(w int) string {
	st := m.tmux
	var lines []string
	if st.loading {
		lines = append(lines, m.styles().path.Render("Looking for tmux sessions…"))
	}
	if st.notice != "" {
		for _, line := range wrap(st.notice, w) {
			lines = append(lines, m.styles().path.Render(line))
		}
	}
	if st.filtering {
		lines = append(lines, m.styles().path.Render("Filter: "+oneLine(st.filter)+"_  (")+m.shortcutHints(" · ", "Enter", "keep", "Esc", "cancel")+m.styles().path.Render(")"))
		return m.rule(w) + "\n" + m.footerLines(lines, w)
	}
	hints := []string{"R", "Refresh", "?", "Help", "Esc", "Back"}
	if len(st.windows) > 0 {
		hints = append([]string{"↑↓/jk", "Select", "Enter", "Attach", "/", "Filter"}, hints...)
	}
	return m.rule(w) + "\n" + m.footerLines(append(lines, m.hintLines(w, hints...)...), w)
}

// tmuxList renders the windows below the sessions they are in. titled
// adds the conversation, for when there is no room for it elsewhere.
func (m *appModel) tmuxList(w, h int, titled bool) string {
	st := m.tmux
	st.height = h
	list := st.visible()
	switch {
	case st.err != "":
		return strings.Join(wrap(oneLine(st.err), w), "\n")
	case len(st.windows) == 0 && st.loading:
		return ""
	case len(st.windows) == 0:
		return strings.Join(wrap("No tmux sessions. Open a conversation with r, f or n to start one.", w), "\n")
	case len(list) == 0:
		return strings.Join(wrap("No windows match the filter.", w), "\n")
	}
	count := map[string]int{}
	for _, window := range list {
		count[window.target.SessionID]++
	}
	var lines []string
	keep := 0
	for i, window := range list {
		if i == 0 || list[i-1].target.SessionID != window.target.SessionID {
			lines = append(lines, m.tmuxSessionLine(window, count[window.target.SessionID], w))
		}
		if i == st.sel {
			keep = len(lines)
		}
		lines = append(lines, m.tmuxWindowLine(window, i == st.sel, titled, w))
	}
	return windowLines(lines, keep, h)
}

func (m *appModel) tmuxSessionLine(window tmuxWindow, windows, w int) string {
	right := counted(windows, "window")
	name := truncate(oneLine(window.session), max(1, w-lipgloss.Width(right)-3))
	gap := max(1, w-1-lipgloss.Width(name)-lipgloss.Width(right))
	return " " + m.styles().purpose.Render(name) + strings.Repeat(" ", gap) + m.styles().muted.Render(right)
}

func (m *appModel) tmuxWindowLine(window tmuxWindow, selected, titled bool, w int) string {
	number := itoa(window.index)
	text := number + strings.Repeat(" ", max(1, 4-len(number))) + window.text()
	if titled && window.title != "" {
		text += " · " + window.title
	}
	text = truncate(text, max(1, w-3))
	if !selected {
		return "   " + m.styles().base.Render(text)
	}
	line := " " + m.styles().accent.Render(m.selectionMarker()) + text
	return m.paintBackground(m.styles().selected.Width(w).Render(line), true)
}

func (window tmuxWindow) attachedText() string {
	switch window.attached {
	case 0:
		return "no"
	case 1:
		return "yes"
	default:
		return itoa(window.attached) + " terminals"
	}
}

func (m *appModel) tmuxDetail(w int) string {
	window, ok := m.tmux.selected()
	if !ok {
		return ""
	}
	st := m.styles()
	lines := []string{st.heading.Render(truncate(window.text(), w)), st.path.Render(truncate(oneLine(shortenHome(window.path, m.home)), w)), ""}
	if window.title != "" {
		lines = append(lines, st.heading.Render("Conversation"))
		lines = append(lines, wrap(window.title, w)...)
		lines = append(lines, "")
	}
	field := func(name, value string) {
		lines = append(lines, st.muted.Render(name+strings.Repeat(" ", max(1, 13-len(name))))+truncate(value, max(1, w-13)))
	}
	if len(window.others) > 0 {
		field("Also here", strings.Join(window.others, ", "))
	}
	field("Last active", m.lastActive(window))
	field("Attached", window.attachedText())
	return strings.Join(lines, "\n")
}

func (m *appModel) lastActive(window tmuxWindow) string {
	if window.activity.IsZero() {
		return "unknown"
	}
	return relativeTime(&window.activity, m.now())
}

// tmuxSummary is the detail for a narrow terminal, below the list.
func (m *appModel) tmuxSummary(w int) []string {
	window, ok := m.tmux.selected()
	if !ok || m.isWide() {
		return nil
	}
	title := window.title
	if title == "" {
		title = window.text()
	}
	return []string{
		m.styles().purpose.Render(truncate(title, w)),
		m.styles().path.Render(truncate(oneLine(shortenHome(window.path, m.home)), w)),
		m.styles().muted.Render(truncate("Last active "+m.lastActive(window)+" · Attached "+window.attachedText(), w)),
	}
}
