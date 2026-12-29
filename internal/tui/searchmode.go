package tui

import (
	"context"
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// searchState is the explicit cross-session content search mode.
type searchState struct {
	query   string
	editing bool
	ran     bool
	groups  []searchGroup
	cursor  int // index into entries()
	status  string
	cut     []string // source paths of matching sessions the limit left out
	// A search runs as a command. gen identifies the latest one, so
	// results of replaced or cancelled searches are dropped.
	running bool
	gen     int
	cancel  context.CancelFunc
	// Snapshot of home scope, restored when search closes so
	// broadening never leaks into the overview.
	savedWindow  int
	savedProject string
	savedHarness model.Provider
	savedSel     int
	savedFilter  string
	savedSource  string // the selected session, which may move
	savedManual  bool   // whether the time window had been chosen
	// The reader's place in the overview of the selected session, which
	// showing another one here would reset.
	savedScroll   int
	savedLayout   overviewLayout
	savedFind     overviewFindState
	savedExpanded bool // recorded work
	ranScope      searchScope
	note          string // why the last key did nothing
	// peeking means the overview of a matched session is shown over
	// the results, with these to put back when it closes.
	peeking    bool
	peekFocus  focusPane
	peekedOpen bool
	peekWide   bool
	// expanded before the overview's session was revealed
	peekExpanded map[string]bool
}

// searchScope is what the selectors can change about a search.
type searchScope struct {
	window  int
	project string
	harness model.Provider
}

func (m *appModel) searchScope() searchScope {
	return searchScope{m.windowDays, m.project, m.harness}
}

// searchDoneMsg carries one finished content search.
type searchDoneMsg struct {
	st     *searchState
	gen    int
	query  string
	result index.ContentResult
	err    error
}

// stop cancels a running search and disowns its result.
func (st *searchState) stop() {
	st.gen++
	st.running = false
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
}

type searchGroup struct {
	row   index.SessionRow
	field string // metadata field name, or "" for content matches
	hits  []index.SearchHit
	count int
}

type searchEntry struct {
	group int
	hit   int // -1 for a metadata entry
}

// scopedSessions applies time, harness, and project filters only:
// content search scope never includes the metadata text filter.
func (m *appModel) scopedSessions() []index.SessionRow {
	var out []index.SessionRow
	for _, s := range m.sessions {
		if !m.inWindow(s) {
			continue
		}
		if m.harness != "" && s.Provider != m.harness {
			continue
		}
		if !m.inProject(s) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func (m *appModel) openSearch() {
	m.search = &searchState{
		editing:      true,
		savedWindow:  m.windowDays,
		savedProject: m.project,
		savedHarness: m.harness,
		savedSel:     m.sel,
		savedFilter:  m.filterText,
		savedManual:  m.manualWindow,

		savedScroll:   m.overviewScroll,
		savedLayout:   m.overviewLayout,
		savedFind:     m.overviewFind,
		savedExpanded: m.workExpanded,
	}
	if c, ok := m.selected(); ok {
		m.search.savedSource = c.row.SourcePath
	}
}

// closeSearch leaves search mode and restores the home scope that
// was active when search opened, undoing any broadening.
func (m *appModel) closeSearch() {
	if m.search == nil {
		return
	}
	m.closePeek()
	m.search.stop() // first, so nothing below waits on it
	m.windowDays = m.search.savedWindow
	m.project = m.search.savedProject
	m.harness = m.search.savedHarness
	m.sel = m.search.savedSel
	m.manualWindow = m.search.savedManual
	found := false
	for i, c := range m.cards() {
		if c.row.SourcePath == m.search.savedSource {
			m.sel, found = i, true
			m.overviewScroll, m.overviewLayout = m.search.savedScroll, m.search.savedLayout
			m.overviewFind, m.workExpanded = m.search.savedFind, m.search.savedExpanded
			break
		}
	}
	m.search = nil
	if !found {
		m.endFullScreen()
	}
	m.clampSelection()
	m.refreshDetail()
}

func (m *appModel) onSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	st := m.search
	s := msg.String()
	if st.editing {
		switch s {
		case "esc":
			m.closeSearch()
		case "enter":
			st.editing = false
			return m, m.runContentSearch()
		case "backspace":
			runes := []rune(st.query)
			if len(runes) > 0 {
				st.query = string(runes[:len(runes)-1])
			}
		default:
			if msg.Text != "" {
				st.query += msg.Text
			}
		}
		return m, nil
	}
	st.note = ""
	switch s {
	case "w":
		m.openSelector(selectorTime)
	case "h":
		m.openSelector(selectorHarness)
	case "?":
		m.openHelp()
	case "c":
		m.copySearchHit()
	case "esc", "q":
		m.closeSearch()
		return m, nil
	case "j", "down":
		if st.cursor < len(st.entries())-1 {
			st.cursor++
		}
	case "k", "up":
		if st.cursor > 0 {
			st.cursor--
		}
	case "enter":
		m.openSearchEntry()
	case "/", "s":
		st.stop()
		st.editing = true
	case "a": // broaden: All time
		m.windowDays = 0
		return m, m.runContentSearch()
	case "P": // broaden: all projects
		m.project = ""
		return m, m.runContentSearch()
	case "H": // broaden: all harnesses
		m.harness = ""
		return m, m.runContentSearch()
	}
	return m, nil
}

func (st *searchState) entries() []searchEntry {
	var out []searchEntry
	for gi, g := range st.groups {
		if g.field != "" {
			out = append(out, searchEntry{group: gi, hit: -1})
		}
		for hi := range g.hits {
			out = append(out, searchEntry{group: gi, hit: hi})
		}
	}
	return out
}

// runContentSearch replaces any running search with a command for
// the current query and scope.
func (m *appModel) runContentSearch() tea.Cmd {
	st := m.search
	st.stop()
	st.ran = true
	st.cursor = 0
	st.groups = nil
	st.status, st.cut = "", nil
	st.ranScope = m.searchScope()
	query := strings.TrimSpace(st.query)
	content := m.deps.content
	if query == "" || content == nil {
		return nil
	}
	scoped := m.scopedSessions()
	paths := make([]string, 0, len(scoped))
	for _, s := range scoped {
		paths = append(paths, s.SourcePath)
	}
	ctx, cancel := context.WithCancel(m.ctx)
	st.running, st.cancel = true, cancel
	gen := st.gen
	return func() tea.Msg {
		result, err := content(ctx, query, paths, 50)
		return searchDoneMsg{st: st, gen: gen, query: query, result: result, err: err}
	}
}

// applySearch shows a finished search, unless it was superseded.
// Metadata matches are added from the sessions still in scope.
func (m *appModel) applySearch(msg searchDoneMsg) {
	st := m.search
	if st == nil || msg.st != st || msg.gen != st.gen {
		return
	}
	st.stop()
	if msg.err != nil {
		st.status = "Search unavailable; some sources may be only partially indexed."
		return
	}
	query := msg.query
	scoped := m.scopedSessions()
	present := make(map[string]bool, len(scoped))
	for _, s := range scoped {
		present[s.SourcePath] = true
	}
	groupsByPath := map[string]int{}
	var contentOnly []searchGroup
	for _, cg := range msg.result.Groups {
		if !present[cg.Row.SourcePath] {
			continue
		}
		groupsByPath[cg.Row.SourcePath] = len(contentOnly)
		contentOnly = append(contentOnly, searchGroup{row: cg.Row, hits: cg.Hits, count: cg.Count})
	}
	// A cut session matched in its content, only less well than those
	// shown, so its metadata must not put it above them.
	cut := make(map[string]bool, len(msg.result.Cut))
	for _, path := range msg.result.Cut {
		cut[path] = true
	}
	st.cut = msg.result.Cut
	terms := queryTerms(query)
	containsAll := func(text string) bool {
		lower := strings.ToLower(text)
		for _, term := range terms {
			if !strings.Contains(lower, strings.ToLower(term)) {
				return false
			}
		}
		return len(terms) > 0
	}
	var purposeMeta, directoryMeta []searchGroup
	for _, s := range scoped {
		field := ""
		switch {
		case containsAll(s.Purpose) || containsAll(s.Title):
			field = "Purpose"
		case containsAll(s.CWD):
			field = "Directory"
		}
		if field == "" || cut[s.SourcePath] {
			continue
		}
		if idx, ok := groupsByPath[s.SourcePath]; ok {
			contentOnly[idx].field = field
		} else if field == "Purpose" {
			purposeMeta = append(purposeMeta, searchGroup{row: s, field: field})
		} else {
			directoryMeta = append(directoryMeta, searchGroup{row: s, field: field})
		}
	}
	rest := contentOnly
	// Purpose metadata first, then relevance-ranked content, then
	// directory-only metadata.
	st.groups = append(append(purposeMeta, rest...), directoryMeta...)
	if len(st.groups) == 0 {
		st.status = "No matches in the current scope."
	}
}

func (m *appModel) openSearchEntry() {
	st := m.search
	entries := st.entries()
	if st.cursor < 0 || st.cursor >= len(entries) {
		return
	}
	e := entries[st.cursor]
	g := st.groups[e.group]
	if e.hit < 0 {
		m.openPeek(g)
		return
	}
	hit := g.hits[e.hit]
	m.openTranscript(g.row, hit.Seq, true)
	// Carry the query over, so the passage is highlighted and its
	// other matches can be stepped through.
	m.transcript.query = st.query
	m.runTranscriptSearch(m.transcript)
}

// rescopedSearch searches again once a selector opened from the
// results has closed with a different scope.
func (m *appModel) rescopedSearch() tea.Cmd {
	st := m.search
	if st == nil || st.peeking || !st.ran || m.overlay != overlayNone || st.ranScope == m.searchScope() {
		return nil
	}
	return m.runContentSearch()
}

// copySearchHit previews the passage of the selected result, as the
// transcript does for a message.
func (m *appModel) copySearchHit() {
	st := m.search
	entries := st.entries()
	if st.cursor < 0 || st.cursor >= len(entries) {
		return
	}
	e := entries[st.cursor]
	if e.hit < 0 {
		st.note = "A metadata match has no passage to copy; Enter opens the session."
		return
	}
	g := st.groups[e.group]
	seq := g.hits[e.hit].Seq
	st.note = "That passage can no longer be read from the index."
	if m.deps.around == nil {
		return
	}
	msgs, _, _, err := m.deps.around(m.ctx, g.row.SourcePath, seq, 0, 0)
	if err != nil || len(msgs) == 0 || msgs[0].Seq != seq {
		return
	}
	st.note = ""
	item := contextItem("Copy message",
		provenanceHeader(g.row)+"\n\n"+excerptBlock(roleLabel(msgs[0])+" message", excerptOf(msgs[0])))
	m.copyPreview, m.copyState, m.copyScroll, m.copyReturn = &item, "", 0, "search"
	m.overlay = overlayCopyPreview
}

// helpLines is the help text, which for search results lists their own
// keys.
func (m *appModel) helpLines(lines []string) []string {
	if m.tmux != nil {
		return []string{
			m.styles().heading.Render("Keys"), "",
			"tmux sessions:",
			"↑↓/jk        Select a window",
			"PgUp/PgDown  Move a page",
			"Enter        Attach to the window",
			"/            Filter sessions and windows",
			"R            Refresh",
			"?            This help",
			"Esc / q / x  Back",
		}
	}
	if m.search == nil || m.search.peeking || m.transcript != nil {
		return lines
	}
	return []string{
		m.styles().heading.Render("Keys"), "",
		"Search results:",
		"↑↓/jk        Select a result",
		"Enter        Open the passage or session",
		"/ or s       Edit the query",
		"w            Time-window selector",
		"h            Harness selector",
		"a            All time",
		"P            All projects",
		"H            All harnesses",
		"c            Copy the passage with its source",
		"?            This help",
		"Esc / q      Back",
	}
}

// openPeek shows the overview of a session matched by its metadata,
// keeping the results underneath. The search scope, which found the
// session, stays in force; only the list filter could still hide it.
func (m *appModel) openPeek(g searchGroup) {
	st := m.search
	m.filterText = ""
	expanded := maps.Clone(m.expanded)
	m.invalidateCards()
	if !m.selectSession(g.row.SourcePath) {
		m.filterText = st.savedFilter
		m.invalidateCards()
		return
	}
	st.peeking, st.peekFocus, st.peekedOpen = true, m.focus, m.overviewOpen
	st.peekWide, st.peekExpanded = m.isWide(), expanded
	m.focus, m.overviewOpen = focusOverview, true
	m.overviewToTop()
	m.notice = "Matched in " + g.field + ": " + purposeOrUnavailable(g.row)
}

func (m *appModel) peeking() bool { return m.search != nil && m.search.peeking }

// closePeek returns from such an overview to the results.
func (m *appModel) closePeek() {
	if !m.peeking() {
		return
	}
	st := m.search
	st.peeking = false
	m.focus, m.overviewOpen = st.peekFocus, st.peekedOpen
	// A resize meanwhile applies to what was open underneath too.
	if st.peekWide != m.isWide() && (m.focus == focusOverview || m.overviewOpen) {
		m.focus, m.overviewOpen = focusOverview, m.fullScreen || !m.isWide()
	}
	m.expanded = st.peekExpanded
	m.filterText = st.savedFilter
	m.invalidateCards()
	m.overviewFind = overviewFindState{}
	m.notice = ""
}

// leavesPeek reports whether an overview key means going back to the
// results.
func (m *appModel) leavesPeek(s string) bool {
	return m.peeking() && !m.overviewFind.editing && (s == "esc" || s == "q" || s == "s")
}

// selectSession moves home selection to a session, expanding its
// parent first when the session is a collapsed child.
func (m *appModel) selectSession(sourcePath string) bool {
	target, found := func() (index.SessionRow, bool) {
		for _, s := range m.sessions {
			if s.SourcePath == sourcePath {
				return s, true
			}
		}
		return index.SessionRow{}, false
	}()
	if found && target.ParentID != "" {
		for _, s := range m.sessions {
			if s.Provider == target.Provider && s.Store == target.Store && s.ID == target.ParentID {
				m.expanded[s.SourcePath] = true
				m.invalidateCards()
			}
		}
	}
	return m.selectCard(sourcePath)
}

// selectCard moves home selection to a session already listed.
func (m *appModel) selectCard(sourcePath string) bool {
	for i, c := range m.cards() {
		if c.row.SourcePath == sourcePath {
			m.sel = i
			m.refreshDetail()
			return true
		}
	}
	return false
}

// viewSearch renders the cross-session search mode.
func (m *appModel) viewSearch(w, h int) string {
	st := m.search
	header := m.searchTitle(st, w) + "\n" +
		m.styles().muted.Render(truncate(m.windowLabel()+" · "+m.projectLabel()+" · "+m.harnessLabel(), w)) + "\n" +
		"Query: " + truncate(oneLine(st.query)+searchCursor(st), max(1, w-7)) + "\n"
	// Why something happened goes above the results, clear of the
	// footer's line limit.
	if st.note != "" {
		for _, line := range wrap(st.note, w) {
			header += m.styles().path.Render(line) + "\n"
		}
	}
	header += m.rule(w)
	footer := m.rule(w) + "\n" + m.footerLines(strings.Split(m.searchFooter(st), "\n"), w)
	bodyH := h - lipgloss.Height(header) - lipgloss.Height(footer)
	if bodyH < 1 {
		bodyH = 1
	}
	var lines []string
	cursorLine := 0
	entryIdx := 0
	for gi, g := range st.groups {
		title := purposeOrUnavailable(g.row)
		meta := oneLine(projectName(g.row.CWD)) + " · " + providerLabel(g.row.Provider)
		if g.field != "" {
			meta += " · matched in " + g.field
		}
		if g.count == 1 {
			meta += " · 1 match"
		} else if g.count > 1 {
			meta += fmt.Sprintf(" · %d matches", g.count)
		}
		lines = append(lines, m.styles().heading.Render(truncate(title, w)), m.styles().muted.Render(truncate(meta, w)))
		_ = gi
		if g.field != "" {
			if entryIdx == st.cursor {
				cursorLine = len(lines)
			}
			lines = append(lines, "  "+markerFor(entryIdx == st.cursor)+"Metadata match in "+g.field)
			entryIdx++
		}
		for _, hit := range g.hits {
			if entryIdx == st.cursor {
				cursorLine = len(lines)
			}
			kind := "conversation"
			switch hit.Kind {
			case "tool_output":
				kind = "tool output"
			case "tool_call":
				kind = "tool call"
			}
			room := max(1, w-lipgloss.Width(kind)-6)
			snippet := renderSnippet(aroundMatch(hit.Snippet, room), m.styles().match)
			lines = append(lines, "  "+markerFor(entryIdx == st.cursor)+m.styles().muted.Render(kind+"  ")+truncate(snippet, room))
			entryIdx++
		}
		lines = append(lines, "", m.rule(w))
	}
	if st.running {
		lines = append(lines, "Searching…")
	}
	if st.ran && !st.running && len(st.groups) == 0 && !st.editing {
		lines = append(lines, "No matches in the current scope.", "", "Broaden: a All time · P All projects · H All harnesses · / Edit query")
	}
	body := windowLines(lines, cursorLine, bodyH)
	return lipgloss.JoinVertical(lipgloss.Left, header, fitPane(body, w, bodyH), footer)
}

// aroundMatch drops the start of a snippet when its first match would
// not fit in width, keeping some of the text that leads to it.
func aroundMatch(snippet string, width int) string {
	snippet = oneLine(snippet)
	before, rest, found := strings.Cut(snippet, index.MatchStart)
	if !found {
		return snippet
	}
	before = strings.ReplaceAll(before, index.MatchEnd, "")
	match, _, _ := strings.Cut(rest, index.MatchEnd)
	room := width - lipgloss.Width(match) - 2 // the brackets
	if lipgloss.Width(before) <= room {
		return snippet
	}
	// A third of the width leads up to the match, after the ellipsis.
	keep := max(0, min(room-1, width/3))
	drop := lipgloss.Width(before) - keep
	tail := ansi.TruncateLeft(before, drop, "")
	for lipgloss.Width(tail) > keep { // a wide character straddled the cut
		drop++
		tail = ansi.TruncateLeft(before, drop, "")
	}
	return "…" + tail + index.MatchStart + rest
}

// searchTitle names the view and, when results were left out, how
// many of the matching sessions are listed; a narrow view keeps the
// count rather than the name.
func (m *appModel) searchTitle(st *searchState, w int) string {
	title := m.styles().heading.Render("Search session content")
	if len(st.cut) == 0 {
		return title
	}
	count := "Showing " + itoa(len(st.groups)) + " of " + itoa(len(st.groups)+len(st.cut)) + " sessions"
	if both := title + m.styles().path.Render(" · "+count); lipgloss.Width(both) <= w {
		return both
	}
	return m.styles().path.Render(truncate(count, w))
}

func searchCursor(st *searchState) string {
	if st.editing {
		return "_"
	}
	return ""
}

func markerFor(selected bool) string {
	if selected {
		return "▌ "
	}
	return "  "
}

func (m *appModel) searchFooter(st *searchState) string {
	if st.editing {
		return m.styles().path.Render("Type to edit · ") + m.shortcutHints(" · ", "Enter", "Search", "Esc", "Back")
	}
	w, _, _, _ := m.viewport()
	lines := m.hintLines(w, "↑↓/jk", "Select", "Enter", "Open", "/", "Edit query", "w", "When", "h", "Harness", "c", "Copy", "a", "All time", "P", "All projects", "H", "All harnesses", "?", "Help", "Esc", "Back")
	if st.status != "" {
		lines = append([]string{m.styles().path.Render(st.status)}, lines...)
	}
	return strings.Join(lines, "\n")
}
