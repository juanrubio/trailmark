package tui

import (
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The project selector filters as the user types, so unlike the other
// selectors it treats every printable key, j and k included, as text.

// projectOptions lists the selector rows for the current query: All
// projects and Current project first, then projects by latest activity.
func (m *appModel) projectOptions() []selectorOption {
	terms := strings.Fields(strings.ToLower(m.selQuery))
	current := 0
	if m.currentProjectAvailable() {
		for _, s := range m.sessions {
			if m.inCurrentProject(s) {
				current++
			}
		}
	}
	all := selectorOption{label: "All projects", name: "All projects", count: len(m.sessions), apply: func(m *appModel) {
		m.project = ""
		m.afterFilterChange()
	}}
	if m.project == "" {
		all.note = "current"
	}
	cur := selectorOption{label: "Current project", count: current, apply: func(m *appModel) {
		if !m.currentProjectAvailable() {
			m.project = ""
			m.afterFilterChange()
			m.notice = "Current project is unavailable here; showing all projects."
			return
		}
		m.project = "current"
		m.afterFilterChange()
	}}
	if !m.currentProjectAvailable() {
		cur.label += " (unavailable)"
	}
	cur.name = cur.label
	if m.project == "current" {
		cur.note = "current"
	}
	var out []selectorOption
	for _, o := range []selectorOption{all, cur} {
		if matchesTerms(terms, o.label) {
			out = append(out, o)
		}
	}
	for _, p := range m.projects() {
		if !matchesTerms(terms, p.name, p.shortPath, p.path) {
			continue
		}
		value := p.value
		o := selectorOption{label: p.path, name: p.name, path: p.shortPath, count: p.count, apply: func(m *appModel) {
			m.project = value
			m.afterFilterChange()
		}}
		if m.project == value {
			o.note = "current"
		}
		out = append(out, o)
	}
	return out
}

type projectEntry struct {
	value     string // stored in appModel.project when chosen
	name      string
	path      string
	shortPath string // home shortened and safe to render
	count     int    // all indexed sessions, whatever the time window
	latest    time.Time
}

// projects lists the distinct session directories, newest activity first.
func (m *appModel) projects() []projectEntry {
	byPath := map[string]int{}
	var out []projectEntry
	for _, s := range m.sessions {
		if s.CWD == "" {
			continue
		}
		i, ok := byPath[s.CWD]
		if !ok {
			i = len(out)
			byPath[s.CWD] = i
			out = append(out, projectEntry{value: s.CWD, path: s.CWD, name: oneLine(projectName(s.CWD)), shortPath: oneLine(shortenHome(s.CWD, m.home))})
		}
		out[i].count++
		if s.LastActivity != nil && s.LastActivity.After(out[i].latest) {
			out[i].latest = *s.LastActivity
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].latest.Equal(out[j].latest) {
			return out[i].latest.After(out[j].latest)
		}
		return out[i].path < out[j].path
	})
	return out
}

// matchesTerms reports whether every term occurs in the name or short
// path. The full path is only consulted for terms starting at the root,
// so a home directory's own segments do not match everything in it.
func matchesTerms(terms []string, name string, paths ...string) bool {
	for _, term := range terms {
		found := strings.Contains(strings.ToLower(name), term)
		for i, p := range paths {
			if i == 0 || strings.HasPrefix(term, "/") {
				found = found || strings.Contains(strings.ToLower(p), term)
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// oneLine makes log-derived text safe to place inside a single row.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, sanitizeText(s))
}

func (m *appModel) onProjectSelectorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	options := m.selectorOptions()
	last := max(0, len(options)-1)
	_, page := m.projectSelectorSize()
	switch msg.String() {
	case "esc":
		if m.selQuery == "" {
			m.overlay = overlayNone
			return m, nil
		}
		m.selQuery = ""
		m.selectCurrentOption()
	case "up":
		m.selCursor = max(0, m.selCursor-1)
	case "down":
		m.selCursor = min(last, m.selCursor+1)
	case "pgup":
		m.selCursor = max(0, m.selCursor-page)
	case "pgdown":
		m.selCursor = min(last, m.selCursor+page)
	case "home":
		m.selCursor = 0
	case "end":
		m.selCursor = last
	case "enter":
		if m.selCursor >= 0 && m.selCursor < len(options) {
			m.applySelector(options[m.selCursor])
			m.overlay = overlayNone
		}
	case "backspace":
		if trimLastRune(&m.selQuery) {
			m.selCursor = 0
		}
	default:
		m.insertText(msg.Text)
	}
	return m, nil
}

// projectSelectorSize is the panel height and the rows of projects it
// shows. The height follows the unfiltered list so typing never resizes it.
func (m *appModel) projectSelectorSize() (height, rows int) {
	_, h, _, _ := m.viewport()
	height = min(h, len(m.projects())+2+6) // two fixed rows, then chrome
	return height, max(1, height-6)        // border, title, query, rule, hint
}

func (m *appModel) viewProjectSelector(w, h int) string {
	options := m.selectorOptions()
	countW := 0
	for _, o := range options {
		countW = max(countW, lipgloss.Width(sessionCount(o.count)))
	}
	names, paths := projectColumns(options, max(1, w-2-countW-2))
	var lines []string
	for i, o := range options {
		marker := "  "
		if i == m.selCursor {
			marker = m.styles().accent.Render(m.selectionMarker())
		}
		text := names[i]
		if paths[i] != "" {
			text += "  " + m.styles().path.Render(paths[i])
		}
		gap := max(1, w-2-lipgloss.Width(text)-countW)
		count := sessionCount(o.count)
		row := truncate(marker+text+strings.Repeat(" ", gap+countW-lipgloss.Width(count))+m.styles().muted.Render(count), w)
		if i == m.selCursor {
			row = m.paintBackground(m.styles().selected.Width(w).Render(row), true)
		}
		lines = append(lines, row)
	}
	if len(lines) == 0 {
		lines = []string{m.styles().muted.Render(truncate("No projects match.", w))}
	}
	rows := max(1, h-4)
	escape := "Close"
	if m.selQuery != "" {
		escape = "Clear"
	}
	arrows := "↑↓"
	if m.ascii {
		arrows = "Up/Down"
	}
	return m.styles().heading.Render("Project") + "\n" +
		truncate("Type to filter: "+m.selQuery+"_", w) + "\n" +
		fitPane(windowLines(lines, m.selCursor, rows), w, rows) + "\n" +
		m.rule(w) + "\n" + truncate(arrows+" Select  Enter Choose  Esc "+escape, w)
}

func sessionCount(n int) string {
	if n == 1 {
		return "1 session"
	}
	return itoa(n) + " sessions"
}

// projectColumns fits each row's name and path into avail cells, keeping
// rows that would otherwise read the same apart.
func projectColumns(options []selectorOption, avail int) (names, paths []string) {
	names, paths = make([]string, len(options)), make([]string, len(options))
	widths := make([]int, len(options))
	seen := map[string][]int{}
	for i, o := range options {
		name := o.name
		if o.note == "current" {
			name += " (current)"
		}
		if o.path == "" {
			names[i] = truncate(name, avail)
			continue
		}
		// The name keeps what the path does not need, and at least half.
		nameW := min(lipgloss.Width(name), max(avail/2, avail-2-lipgloss.Width(o.path)))
		names[i] = elideMiddle(name, nameW)
		widths[i] = max(1, avail-2-lipgloss.Width(names[i]))
		paths[i] = elideMiddle(o.path, widths[i])
		key := names[i] + "\x00" + paths[i]
		seen[key] = append(seen[key], i)
	}
	for _, same := range seen {
		if len(same) < 2 {
			continue
		}
		for _, i := range same {
			shared := 0
			for _, j := range same {
				if j != i {
					shared = max(shared, commonPrefix(options[i].path, options[j].path))
				}
			}
			paths[i] = elideBefore(options[i].path, shared, widths[i])
		}
	}
	return names, paths
}

// elideMiddle shortens s to w cells, keeping its start and end.
func elideMiddle(s string, w int) string {
	total := lipgloss.Width(s)
	if total <= w || w < 3 {
		return truncate(s, w)
	}
	head := ansi.Truncate(s, (w-1)/2, "")
	keep := w - 1 - lipgloss.Width(head)
	return head + "…" + ansi.TruncateLeft(s, total-keep, "")
}

// elideBefore shows s from the path segment holding rune index at, where
// it first differs from a look-alike.
func elideBefore(s string, at, w int) string {
	runes := []rune(s)
	at = min(at, len(runes)-1)
	start := at
	for start > 0 && runes[start-1] != '/' && at-start < w/2 {
		start--
	}
	return truncate("…"+string(runes[start:]), w)
}

func commonPrefix(a, b string) int {
	ar, br := []rune(a), []rune(b)
	n := 0
	for n < len(ar) && n < len(br) && ar[n] == br[n] {
		n++
	}
	return n
}
