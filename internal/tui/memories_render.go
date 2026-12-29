package tui

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/markdown"
	"github.com/juanrubio/trailmark/internal/memory"
)

// viewMemories mirrors viewMain: a list/detail split on wide
// terminals (same breakpoint and proportions as the session
// overview layout) and list-then-detail on narrow ones.
func (m *appModel) viewMemories(w, h int) string {
	st := m.mem
	if st.sourcesOpen {
		return m.viewMemorySources(w, h)
	}
	header := m.memHeader(w)
	footer := m.memFooter(w)
	bodyH := h - lipgloss.Height(header) - lipgloss.Height(footer)
	if bodyH < 1 {
		bodyH = 1
	}
	var body string
	switch {
	case st.detailOpen:
		body = fitPane(m.memDetail(w, bodyH), w, bodyH)
	case m.isWide():
		listW, detailW := memSplit(w)
		list := fitPane(m.memList(listW-2, bodyH), listW-2, bodyH)
		detail := fitPane(m.memDetail(detailW-2, bodyH), detailW-2, bodyH)
		divider := m.styles().rule.Render(strings.TrimSuffix(strings.Repeat(" "+m.verticalRule()+" \n", bodyH), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Padding(0, 1).Render(list), divider, lipgloss.NewStyle().Padding(0, 1).Render(detail))
	default:
		body = fitPane(m.memList(w, bodyH), w, bodyH)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

// memSplit divides a wide terminal between the list and the detail
// pane; each pane has one column of padding on either side.
func memSplit(w int) (listW, detailW int) {
	listW = max(30, w*45/100)
	return listW, w - listW - 3
}

func (m *appModel) memHeader(w int) string {
	st := m.mem
	scope := st.harnessScopeLabel() + " · " + st.projectScopeLabel() + " · " + memCategorySets[st.catIdx].label
	if st.filterText != "" {
		scope += " · Filter: " + st.filterText
	}
	if st.searchActive {
		scope += " · Search: " + strings.TrimSpace(st.searchQuery)
	}
	// Distinct mode styling: an inverted accent badge instead of
	// the Sessions accent wordmark, and over a single pane an
	// accent-colored rule, so the active mode is recognizable at a
	// glance.
	left := m.styles().modeBadge.Render(" Memories ") + " " + scope
	right := memoryCount(len(st.visibleEntries()))
	line := left
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= w {
		line = left + strings.Repeat(" ", w-lipgloss.Width(left)-lipgloss.Width(right)) + right
	} else {
		line = truncate(left, w)
	}
	raised := m.styles().raised.Width(w).Render(line)
	if !m.noColor {
		raised = m.restoreSurface(raised, m.palette().raised)
	}
	if m.isWide() && !st.detailOpen {
		return raised + "\n" + m.paneRule(w, "Memories", "Detail", m.memDetailActive())
	}
	return raised + "\n" + m.styles().accent.Render(strings.Repeat(m.horizontalRule(), max(0, w)))
}

func (m *appModel) memFooter(w int) string {
	st := m.mem
	var lines []string
	if st.loading {
		lines = append(lines, m.styles().path.Render("Loading memories…"))
	}
	if st.notice != "" {
		lines = append(lines, m.styles().path.Render(st.notice))
	}
	switch st.editing {
	case "filter":
		lines = append(lines, m.styles().path.Render("Filter: "+st.filterText+"_  (")+m.shortcutHints(" · ", "Enter", "keep", "Esc", "cancel")+m.styles().path.Render(")"))
		return m.rule(w) + "\n" + m.footerLines(lines, w)
	case "search":
		lines = append(lines, m.styles().path.Render("Search content: "+st.searchQuery+"_  (")+m.shortcutHints(" · ", "Enter", "search", "Esc", "cancel")+m.styles().path.Render(")"))
		return m.rule(w) + "\n" + m.footerLines(lines, w)
	}
	keys := []string{"↑↓/jk", "Select", "Enter", "Open"}
	if st.detailActive() {
		keys = []string{"↑↓/jk", "Scroll"}
		if _, ok := st.selectedEntry(); ok && !st.detailOpen {
			keys = append(keys, "Enter", "Full screen")
		}
	}
	if !st.detailOpen {
		keys = append(keys, "Tab", "Focus")
	}
	back := "Back"
	if m.memTwoPanesNext() {
		back = "Two panes"
	}
	lines = append(lines, m.hintLines(w, append(keys, "/", "Filter", "s", "Search", "n/N", "Matches", "h", "Harness", "p", "Project", "a", "Categories", "v", switchLabel(st.raw), "o", "Open reference", "c", "Copy", "i", "Sources", "R", "Refresh", "?", "Help", "m", "Sessions", "Esc", back)...)...)
	return m.rule(w) + "\n" + m.footerLines(lines, w)
}

// memList renders the entry list into h lines, with search snippets
// under each entry while a content search is active.
func (m *appModel) memList(w, h int) string {
	st := m.mem
	st.listHeight = h
	if st.catalog == nil {
		if st.loadErr != "" {
			return st.loadErr + "\n\nPress R to retry, or i to see source status."
		}
		return "Loading memories…"
	}
	if len(st.catalog.Sources) == 0 {
		return strings.Join(wrap("No memory sources were found on this machine.", w), "\n") + "\n\n" +
			strings.Join(wrap("Trailmark looks beside your Claude Code and Codex session stores. To add a memory location, use Add memory root in Settings (, from the Sessions view) or add it under memory_roots in Trailmark's configuration, then press R here. Press i for source status.", w), "\n")
	}
	entries := st.visibleEntries()
	if len(entries) == 0 {
		switch {
		case st.searchActive:
			return strings.Join(wrap(fmt.Sprintf("No matches for %q in the current scope.", strings.TrimSpace(st.searchQuery)), w), "\n") + "\n\nPress s to edit the search, or broaden with h (harness), p (project), or a (categories)."
		case len(st.catalog.Entries) == 0:
			return "No memories found in the configured sources.\n\nPress i to review source coverage, or R to refresh."
		default:
			return "No memories match the current filters.\n\nActive scope: " + st.harnessScopeLabel() + " · " + st.projectScopeLabel() + " · " + memCategorySets[st.catIdx].label + "\nPress h, p, or a to adjust the scope, or / to edit the filter."
		}
	}
	// Only the cards in view are built, as in the session list: where
	// each falls follows from what it shows.
	start := make([]int, len(entries)+1) // one extra for the total
	for i := range entries {
		start[i+1] = start[i] + st.memBlockHeight(i)
	}
	selectedLine := 0
	if st.sel >= 0 && st.sel < len(entries) {
		selectedLine = start[st.sel]
	}
	from, to := 0, start[len(entries)]
	if h > 0 && to > h {
		from = scrollStart(to, selectedLine-h/2, h)
		to = from + h
	}
	first := sort.Search(len(entries), func(i int) bool { return start[i+1] > from })
	var lines []string
	for i := first; i < len(entries) && start[i] < to; i++ {
		lines = append(lines, m.memBlockLines(entries[i], i, w)...)
	}
	above := from - start[first]
	return strings.Join(lines[above:above+to-from], "\n")
}

// memBlockHeight is the number of lines memBlockLines returns.
func (st *memoriesState) memBlockHeight(i int) int {
	height := memCardRows + 1 // and the blank line after it
	if st.searchActive && i < len(st.matches) {
		if st.matches[i].Count > 0 {
			height++
		}
		height += min(maxListSnippets, len(st.matches[i].Snippets))
	}
	return height
}

// memBlockLines is one entry of the list: its card, during a search
// its match count and snippets, and a blank line.
func (m *appModel) memBlockLines(e memory.Entry, i, w int) []string {
	st := m.mem
	lines := m.memCardLines(e, i == st.sel, w)
	if st.searchActive && i < len(st.matches) {
		mt := st.matches[i]
		if mt.Count > 0 {
			label := itoa(mt.Count) + " matches"
			if mt.Count == 1 {
				label = "1 match"
			}
			lines = append(lines, "  "+m.styles().muted.Render(truncate(label, max(1, w-2))))
		}
		for _, sn := range mt.Snippets[:min(maxListSnippets, len(mt.Snippets))] {
			query := strings.TrimSpace(st.searchQuery)
			snippet := st.laidOutSnippet(sn, query, max(1, w-2))
			lines = append(lines, "  "+highlightWithStyle(snippet, query, m.styles().match))
		}
	}
	return append(lines, "")
}

const (
	memCardRows     = 3 // title, project, and details
	maxListSnippets = 2
)

// laidOutSnippet is a search snippet ready for a w-cell line.
func (st *memoriesState) laidOutSnippet(sn, query string, w int) string {
	if st.snippets == nil || st.snippetWidth != w {
		st.snippets, st.snippetWidth = map[string]string{}, w
	}
	line, ok := st.snippets[sn]
	if !ok {
		line = centreOnMatch(oneLine(sn), query, w)
		st.snippets[sn] = line
	}
	return line
}

// centreOnMatch cuts a line to w cells around the first
// case-insensitive occurrence of query, marking removed text with an
// ellipsis. Without an occurrence it keeps the start of the line.
func centreOnMatch(line, query string, w int) string {
	total := ansi.StringWidth(line)
	if total <= w {
		return line
	}
	// Lowercase rune by rune so that indexes into the lowered copy
	// still index the original.
	lowered := strings.Map(unicode.ToLower, line)
	needle := strings.Map(unicode.ToLower, query)
	if i := strings.Index(lowered, needle); i >= 0 && needle != "" {
		runes := []rune(line)
		at := utf8.RuneCountInString(lowered[:i])
		end := min(len(runes), at+utf8.RuneCountInString(needle))
		before := ansi.StringWidth(string(runes[:at]))
		// Split the spare cells evenly, keeping one for the leading
		// ellipsis, and give unused trailing room to the lead.
		lead := max(1, (w-ansi.StringWidth(string(runes[at:end])))/2)
		if skip := min(before-lead, total-w); skip > 0 {
			// TruncateLeft keeps a wide character that straddles the
			// cut, so cut further until the whole of it is gone.
			cut := skip + 1
			shortened := ansi.TruncateLeft(line, cut, "…")
			for ansi.StringWidth(shortened) > total-skip {
				cut++
				shortened = ansi.TruncateLeft(line, cut, "…")
			}
			line = shortened
		}
	}
	return truncate(line, w)
}

func (m *appModel) memCardLines(e memory.Entry, selected bool, w int) []string {
	st := m.styles()
	innerW := max(1, w-3)
	title := oneLine(e.Title)
	if title == "" {
		title = "(untitled)"
	}
	project := memEntryProjectShort(e)
	if e.ProjectCWD != "" {
		project += "  " + oneLine(shortenHome(e.ProjectCWD, m.home))
	}
	meta := providerLabel(e.Provider) + " · " + memCategoryLabel(e.Category)
	if !e.ModTime.IsZero() {
		mt := e.ModTime
		age := relativeTime(&mt, m.now())
		if lipgloss.Width(meta)+lipgloss.Width(age)+2 <= innerW {
			meta += strings.Repeat(" ", innerW-lipgloss.Width(meta)-lipgloss.Width(age)) + age
		} else {
			meta += " · " + age
		}
	}
	return m.paintCard([]string{
		st.purpose.Render(truncate(title, innerW)),
		st.path.Render(truncate(project, innerW)),
		st.muted.Render(truncate(meta, innerW)),
	}, selected, m.memDetailActive(), w)
}

// memLine is one detail line; src is its 1-based source line in raw
// mode (0 for headers and formatted text).
type memLine struct {
	text string
	part string // raw mode: the source text within text
	src  int
	item int              // outside the text: which text of the details this is part of
	at   int              // and where in it, roughly, in runes
	body *markdown.Layout // formatted text: the line is a row of this
	row  int
}

// memDetail renders the selected entry: header metadata first, then
// the formatted text or raw source, then recorded references.
func (m *appModel) memDetail(w, h int) string {
	st := m.mem
	st.detailHeight = h
	e, ok := st.selectedEntry()
	if !ok {
		if st.catalog == nil && st.loadErr == "" {
			return "Loading memories…"
		}
		return ""
	}
	lines := m.memDetailLines(e, w)
	st.keepMemTop(memLayout{shown: shownFrom(e), w: w, h: h, raw: st.raw, lines: lines, bodyStart: st.bodyStart, bodyEnd: st.bodyEnd}, e)
	// Reveal the active match once per navigation, then clamp
	// scrolling the same way the overview does. Manual scrolling
	// after the reveal must not snap back to the match.
	if mt := st.matchForSelected(); st.revealPending && st.activeLine > 0 && mt != nil {
		if stops := m.matchStops(e, mt.Lines, w); len(stops) > 0 {
			row := st.bodyStart + stops[st.currentStop(stops)].row
			if row < st.detailScroll || row >= st.detailScroll+h {
				st.detailScroll = max(0, row-h/2)
			}
		}
		st.revealPending = false
	}
	if st.detailScroll != st.layout.scroll {
		st.layout.top = nil
	}
	st.detailScroll = scrollStart(len(lines), st.detailScroll, h)
	st.layout.scroll = st.detailScroll
	var texts []string
	for _, l := range lines[st.detailScroll:min(len(lines), st.detailScroll+h)] {
		texts = append(texts, m.paintMemLine(l))
	}
	return strings.Join(texts, "\n")
}

func (m *appModel) memDetailLines(e memory.Entry, w int) []memLine {
	st := m.mem
	var lines []memLine
	item := 0
	addRows := func(rows []string) {
		item++
		at := 0
		for _, row := range rows {
			lines = append(lines, memLine{text: row, item: item, at: at})
			at += utf8.RuneCountInString(ansi.Strip(row)) + 1
		}
	}
	add := func(text string) { addRows([]string{text}) }
	addWrapped := func(text string) { addRows(wrap(oneLine(text), w)) }
	title := oneLine(e.Title)
	if title == "" {
		title = "(untitled)"
	}
	addRows(strings.Split(m.styles().purpose.Render(strings.Join(wrap(title, w), "\n")), "\n"))
	addWrapped(providerLabel(e.Provider) + " · " + memCategoryLabel(e.Category) + " · " + memEntryProjectShort(e))
	add("")
	project := "Project: "
	switch {
	case e.ProjectCWD != "":
		project += shortenHome(e.ProjectCWD, m.home)
		if label := memEvidenceLabel(e.ProjectEvidence); label != "" {
			project += " (" + label + ")"
		}
	case e.ProjectEvidence == "global":
		project += "Global (recorded as global)"
	default:
		project += "Unknown (no recorded association)"
	}
	addWrapped(project)
	source := "Source: " + shortenHome(e.Path, m.home)
	if e.StartLine > 0 {
		source += ":" + itoa(e.StartLine)
		if e.EndLine > e.StartLine {
			source += "-" + itoa(e.EndLine)
		}
	}
	addWrapped(source)
	if e.ModTime.IsZero() {
		add("Modified: unknown")
	} else {
		add("Modified: " + e.ModTime.Format("Mon 02 Jan 2006 15:04"))
	}
	if e.RecordedAt != nil {
		add("Recorded: " + e.RecordedAt.Format("Mon 02 Jan 2006 15:04"))
	}
	if e.Type != "" {
		addWrapped("Type: " + e.Type + " (recorded)")
	}
	if e.Description != "" {
		addWrapped("Description: " + e.Description)
	}
	if e.OriginSessionID != "" {
		addWrapped("Origin session: " + e.OriginSessionID)
	}
	if e.ThreadID != "" {
		addWrapped("Thread: " + e.ThreadID)
	}
	if len(e.HeadingPath) > 0 {
		addWrapped("Section: " + strings.Join(e.HeadingPath, " > "))
	}
	if doc, found := st.document(e.DocumentID); found && doc.Status != "" && doc.Status != "ok" {
		status := "Source status: " + doc.Status
		if doc.Status == "truncated" {
			status += " — showing the readable prefix of this file."
		}
		if doc.StatusDetail != "" {
			status += " " + doc.StatusDetail
		}
		addRows(wrap(m.styles().gold.Render(oneLine(status)), w))
	}
	add("")
	add(m.rule(w))
	var label []string
	for _, l := range wrap(m.memModeLabel(e, w), w) {
		label = append(label, m.styles().muted.Render(l))
	}
	addRows(label)
	st.bodyStart = len(lines)
	if st.raw {
		lines = append(lines, m.memRawLines(e, w)...)
	} else {
		lines = append(lines, m.memBodyLines(e, w)...)
	}
	st.bodyEnd = len(lines)
	add("")
	add(m.styles().muted.Render("References"))
	refs := memReferenceLines(e)
	if len(refs) == 0 {
		add("No references recorded.")
	}
	for _, ref := range refs {
		addWrapped(ref)
	}
	return lines
}

// memRawLines shows the exact source slice with source line
// numbers, highlighting the active search match.
func (m *appModel) memRawLines(e memory.Entry, w int) []memLine {
	st := m.mem
	wrapped := m.memWrappedRaw(e, w)
	query := strings.TrimSpace(st.searchQuery)
	if st.activeLine == 0 || query == "" {
		return wrapped
	}
	out := slices.Clone(wrapped)
	for i, l := range out {
		if l.src == st.activeLine {
			gutter := strings.TrimSuffix(l.text, l.part)
			out[i].text = gutter + highlightWithStyle(l.part, query, m.styles().match)
		}
	}
	return out
}

// memWrappedRaw is the numbered, wrapped source, cached because a
// large file takes long enough to lay out to stall every frame.
// All source text is sanitized of terminal escape and control
// sequences before display. Callers must not modify the result.
func (m *appModel) memWrappedRaw(e memory.Entry, w int) []memLine {
	st := m.mem
	key := e.ID + "|" + itoa(w) + "|" + m.themeName + "|" + strconv.FormatBool(m.lightTheme) + strconv.FormatBool(m.noColor)
	if lines, ok := st.rawLines.get(key); ok {
		return lines
	}
	raw := e.RawText
	if raw == "" {
		raw = e.Text
	}
	srcLines := strings.Split(strings.TrimSuffix(sanitizeText(raw), "\n"), "\n")
	numW := len(itoa(max(1, e.EndLine)))
	bodyW := max(1, w-numW-1)
	muted := m.styles().muted
	var out []memLine
	for i, l := range srcLines {
		src := e.StartLine + i
		l = strings.ReplaceAll(l, "\t", "    ")
		for j, part := range wrapPreserve(l, bodyW) {
			num := strings.Repeat(" ", numW)
			if j == 0 {
				num = fmt.Sprintf("%*d", numW, src)
			}
			out = append(out, memLine{text: muted.Render(num) + " " + part, part: part, src: src})
		}
	}
	st.rawLines.put(key, out)
	return out
}

// noBody stands for the text of a note that has none.
const noBody = "This entry has no body text. Press v for the raw source."

// memBodyLines is the formatted text of a note, or its source if it
// cannot be formatted.
func (m *appModel) memBodyLines(e memory.Entry, w int) []memLine {
	if strings.TrimSpace(sanitizeText(e.Text)) == "" {
		var lines []memLine
		for _, l := range wrap(noBody, w) {
			lines = append(lines, memLine{text: l})
		}
		return lines
	}
	body := m.memBody(e, w)
	lines := make([]memLine, len(body.Lines))
	for i := range lines {
		lines[i] = memLine{body: body, row: i}
	}
	return lines
}

// paintMemLine is a line as it is drawn. Formatted text is only painted
// when it is on screen.
func (m *appModel) paintMemLine(l memLine) string {
	if l.body != nil {
		return m.paintLine(l.body.Row(l.row))
	}
	return l.text
}

// memModeLabel names what the body below shows.
func (m *appModel) memModeLabel(e memory.Entry, w int) string {
	if m.mem.raw {
		return "Raw source · v shows it formatted"
	}
	if strings.TrimSpace(e.Text) != "" {
		if note := notFormatted(m.memBody(e, w)); note != "" {
			return note + " · v shows line numbers"
		}
	}
	return "Formatted · v shows the source"
}

// memReferenceLines lists recorded references with their resolution
// status. External links are shown as text and never opened.
func memReferenceLines(e memory.Entry) []string {
	var out []string
	for _, ref := range e.References {
		raw := oneLine(ref.Raw)
		label := raw
		switch ref.Kind {
		case "note":
			label = "Note: " + raw
		case "session":
			label = "Session: " + raw
			if ref.SessionID != "" {
				label = "Session: " + ref.SessionID
			}
		case "url":
			label = "Link: " + raw
		default:
			label = "Path: " + raw
		}
		status := "unavailable"
		switch ref.Status {
		case "resolved":
			status = "available · o opens"
		case "external":
			status = "external (not opened)"
		}
		out = append(out, label+" · "+status)
	}
	if len(out) == 0 {
		if e.OriginSessionID != "" {
			out = append(out, "Session: "+e.OriginSessionID+" · o opens if indexed")
		}
		if e.ThreadID != "" {
			out = append(out, "Session: "+e.ThreadID+" · o opens if indexed")
		}
	}
	return out
}

func (st *memoriesState) document(id string) (memory.Document, bool) {
	if st.catalog == nil || id == "" {
		return memory.Document{}, false
	}
	for _, doc := range st.catalog.Documents {
		if doc.ID == id {
			return doc, true
		}
	}
	return memory.Document{}, false
}

// viewMemorySources is the coverage overlay: every source root with
// its state and counts, plus any documents needing attention.
func (m *appModel) viewMemorySources(w, h int) string {
	st := m.mem
	lines := []string{m.styles().heading.Render("Memory sources"), ""}
	if st.catalog == nil {
		if st.loadErr != "" {
			lines = append(lines, st.loadErr)
		} else {
			lines = append(lines, "Loading memories…")
		}
	} else {
		if len(st.catalog.Sources) == 0 {
			lines = append(lines, wrap("No memory sources were found. Add a memory location with Add memory root in Settings (, from the Sessions view), then press R to refresh.", w)...)
		}
		for _, src := range st.catalog.Sources {
			lines = append(lines, m.styles().heading.Render(truncate(oneLine(providerLabel(src.Provider)+"  "+shortenHome(src.Root, m.home)), w)))
			state := "State: " + src.State
			if src.Detail != "" {
				state += " · " + oneLine(src.Detail)
			}
			lines = append(lines, wrap(state, w)...)
			lines = append(lines, fmt.Sprintf("Documents: %d · Entries: %d", src.Documents, src.Entries))
			for _, s := range src.Skipped {
				lines = append(lines, wrap(oneLine(s), w)...)
			}
			lines = append(lines, "")
		}
		var problems []memory.Document
		for _, doc := range st.catalog.Documents {
			if doc.Status != "" && doc.Status != "ok" {
				problems = append(problems, doc)
			}
		}
		if len(problems) > 0 {
			lines = append(lines, m.styles().heading.Render("Documents needing attention"))
			for _, doc := range problems {
				line := oneLine(shortenHome(doc.Path, m.home)) + " · " + oneLine(doc.Status)
				if doc.StatusDetail != "" {
					line += " · " + oneLine(doc.StatusDetail)
				}
				lines = append(lines, wrap(line, w)...)
			}
		}
		if st.loadErr != "" {
			lines = append(lines, "", m.styles().gold.Render(st.loadErr))
		}
	}
	footer := m.rule(w) + "\n" + truncate(m.shortcutHints("  ", "↑↓/jk", "Scroll", "PgUp/PgDown", "Page", "Esc", "Back"), w)
	bodyH := max(1, h-lipgloss.Height(footer))
	st.detailHeight = bodyH
	st.sourcesScroll = scrollStart(len(lines), st.sourcesScroll, bodyH)
	end := min(len(lines), st.sourcesScroll+bodyH)
	body := fitPane(strings.Join(lines[st.sourcesScroll:end], "\n"), w, bodyH)
	return lipgloss.JoinVertical(lipgloss.Left, body, footer)
}
