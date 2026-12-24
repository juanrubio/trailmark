package tui

import (
	"iter"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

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
	return append(out, m.groupOptions(m.projects(), terms, m.project, func(m *appModel, scope string) {
		m.project = scope
		m.afterFilterChange()
	})...)
}

// groupOptions lists the rows of the groups that match terms. current is
// the chosen scope, and choose applies another.
func (m *appModel) groupOptions(groups []projectGroup, terms []string, current string, choose func(m *appModel, scope string)) []selectorOption {
	option := func(p projectEntry, sub bool) selectorOption {
		o := selectorOption{label: p.path, name: p.name, path: p.shortPath, count: p.count, value: p.value, sub: sub, apply: func(m *appModel) {
			choose(m, p.value)
		}}
		if p.value == current {
			o.note = "current"
		}
		return o
	}
	var out []selectorOption
	for _, group := range groups {
		repoMatches := matchesTerms(terms, group.name, group.shortPath, group.path)
		var rows []selectorOption
		for _, child := range group.children {
			if repoMatches || matchesTerms(terms, child.name, child.shortPath, child.path) {
				rows = append(rows, option(child, true))
			}
		}
		if repoMatches || len(rows) > 0 {
			parent := option(group.projectEntry, false)
			parent.context = !repoMatches
			out = append(append(out, parent), rows...)
		}
	}
	return out
}

// projectSelectorOpen reports whether a project selector is open, in
// Sessions or in Memories.
func (m *appModel) projectSelectorOpen() bool {
	return m.overlay == overlaySelector && (m.selector == selectorProject || m.selector == selectorMemProject)
}

// highlightedProject identifies the selector row under the cursor.
func (m *appModel) highlightedProject() projectRow {
	if !m.projectSelectorOpen() {
		return projectRow{}
	}
	options := m.selectorOptions()
	if m.selCursor < 0 || m.selCursor >= len(options) {
		return projectRow{}
	}
	return options[m.selCursor].row()
}

// projectRow identifies a row of a project selector. Regrouping can turn
// a directory into a repository, which changes the value alone.
type projectRow struct {
	value, label string
	sub          bool
}

func (o selectorOption) row() projectRow { return projectRow{o.value, o.label, o.sub} }

// highlightProject puts the cursor back on a row after regrouping.
func (m *appModel) highlightProject(row projectRow) {
	if row == (projectRow{}) {
		return
	}
	options := m.selectorOptions()
	i := slices.IndexFunc(options, func(o selectorOption) bool { return o.row() == row })
	if i < 0 {
		i = slices.IndexFunc(options, func(o selectorOption) bool { return o.label == row.label && o.sub == row.sub })
	}
	if i >= 0 {
		m.selCursor = i
		return
	}
	m.selCursor = max(0, min(m.selCursor, len(options)-1))
}

type projectEntry struct {
	value     string // stored in appModel.project when chosen
	name      string
	path      string
	shortPath string // home shortened and safe to render
	count     int    // all its sessions or memories, whatever other filters
	latest    time.Time
}

// projectGroup is a top-level row, with the directories and worktrees of a
// repository that has more than one below it.
type projectGroup struct {
	projectEntry
	children []projectEntry
}

// projects groups session directories by repository, newest activity first.
func (m *appModel) projects() []projectGroup {
	return m.groupProjects(func(yield func(string, time.Time) bool) {
		for _, s := range m.sessions {
			var at time.Time
			if s.LastActivity != nil {
				at = *s.LastActivity
			}
			if s.CWD != "" && !yield(s.CWD, at) {
				return
			}
		}
	})
}

// groupProjects groups directories by repository, newest first. Each
// use is one session or memory recorded there, and its time.
func (m *appModel) groupProjects(uses iter.Seq2[string, time.Time]) []projectGroup {
	dirs := map[string]*projectEntry{}
	members := map[string][]*projectEntry{}
	var keys []string
	for cwd, at := range uses {
		dir, ok := dirs[cwd]
		if !ok {
			dir = &projectEntry{path: cwd}
			dirs[cwd] = dir
			key := m.projectKey(cwd)
			if members[key] == nil {
				keys = append(keys, key)
			}
			members[key] = append(members[key], dir)
		}
		dir.count++
		if at.After(dir.latest) {
			dir.latest = at
		}
	}
	out := make([]projectGroup, 0, len(keys))
	for _, key := range keys {
		out = append(out, m.projectGroup(key, members[key]))
	}
	sort.SliceStable(out, func(i, j int) bool { return newerProject(out[i].projectEntry, out[j].projectEntry) })
	return out
}

// projectKey names the project of a directory: its repository, or the
// directory itself. No directory starts with repoScope.
func (m *appModel) projectKey(cwd string) string {
	if repo := m.paths[cwd].repo; repo != "" {
		return repoScope + repo
	}
	return cwd
}

func newerProject(a, b projectEntry) bool {
	if !a.latest.Equal(b.latest) {
		return a.latest.After(b.latest)
	}
	return a.path < b.path
}

func (m *appModel) entry(value, name, path string) projectEntry {
	return projectEntry{value: value, name: oneLine(name), path: path, shortPath: oneLine(shortenHome(path, m.home))}
}

func (p *projectEntry) add(dir *projectEntry) {
	p.count += dir.count
	if dir.latest.After(p.latest) {
		p.latest = dir.latest
	}
}

// projectGroup builds the rows for one directory or one repository.
func (m *appModel) projectGroup(key string, dirs []*projectEntry) projectGroup {
	repo, isRepo := strings.CutPrefix(key, repoScope)
	main := m.repos[repo]
	var group projectGroup
	switch {
	case !isRepo:
		group.projectEntry = m.entry(key, projectName(key), key)
	case len(dirs) == 1:
		group.projectEntry = m.entry(key, repoName(main), dirs[0].path)
	default:
		group.projectEntry = m.entry(key, repoName(main), main)
	}
	for _, dir := range dirs {
		group.add(dir)
	}
	if !isRepo || len(dirs) == 1 {
		return group
	}
	// Each distinct directory and worktree root can be chosen alone,
	// unless it would show the same sessions as the repository.
	seen := map[string]bool{}
	for _, dir := range dirs {
		for _, path := range []string{m.paths[dir.path].top, dir.path} {
			if seen[path] {
				continue
			}
			seen[path] = true
			child := m.entry(dirScope+path, m.childName(path, main, m.paths[dir.path].top), path)
			covered := 0
			for _, other := range dirs {
				if m.underDir(other.path, path) {
					covered++
					child.add(other)
				}
			}
			if covered < len(dirs) {
				group.children = append(group.children, child)
			}
		}
	}
	sort.SliceStable(group.children, func(i, j int) bool { return newerProject(group.children[i], group.children[j]) })
	return group
}

// childName says where a directory sits: within the main checkout, or
// within a linked worktree.
func (m *appModel) childName(path, main, top string) string {
	if path == main {
		return "main checkout"
	}
	if top != main && path != top {
		if rel, ok := strings.CutPrefix(path, top+string(filepath.Separator)); ok {
			return projectName(top) + "/" + rel
		}
	}
	if rel, ok := strings.CutPrefix(path, main+string(filepath.Separator)); ok && top == main {
		return rel
	}
	return projectName(path)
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

// selectFirstMatch skips rows shown only to place a match below them.
func (m *appModel) selectFirstMatch() {
	m.selCursor = 0
	for i, o := range m.selectorOptions() {
		if !o.context {
			m.selCursor = i
			return
		}
	}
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
			m.selectFirstMatch()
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
	query := m.selQuery
	m.selQuery = ""
	total := len(m.selectorOptions())
	m.selQuery = query
	height = min(h, total+6)
	return height, max(1, height-6) // border, title, query, rule, hint
}

func (m *appModel) viewProjectSelector(w, h int) string {
	options := m.selectorOptions()
	counted := sessionCount
	if m.selector == selectorMemProject {
		counted = memoryCount
	}
	countW := 0
	for _, o := range options {
		countW = max(countW, lipgloss.Width(counted(o.count)))
	}
	branch := "└ "
	if m.ascii {
		branch = "- "
	}
	names, paths := projectColumns(options, max(1, w-2-countW-2), branch)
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
		count := counted(o.count)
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
		truncate("Type to filter: "+oneLine(m.selQuery)+"_", w) + "\n" +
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
func projectColumns(options []selectorOption, avail int, branch string) (names, paths []string) {
	names, paths = make([]string, len(options)), make([]string, len(options))
	widths := make([]int, len(options))
	seen := map[string][]int{}
	for i, o := range options {
		name := o.name
		if o.sub {
			name = "  " + branch + name
		}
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
