package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
)

const (
	// maxRenderedNoteBytes is the largest note body rendered as
	// Markdown. Glamour takes roughly 10 ms per KiB of mixed
	// Markdown, so this is a few seconds in the background; beyond it
	// the note stays plain text with a notice.
	maxRenderedNoteBytes = 256 << 10
	// memCacheEntries bounds each cache of laid-out note text. One
	// note at the 2 MiB read cap is tens of thousands of lines.
	memCacheEntries = 8
)

// memCache holds the most recently used values, at most
// memCacheEntries of them. The zero value is ready to use.
type memCache[V any] struct {
	values map[string]V
	order  []string // least recently used first
}

func (c *memCache[V]) get(key string) (V, bool) {
	v, ok := c.values[key]
	if ok {
		c.touch(key)
	}
	return v, ok
}

func (c *memCache[V]) put(key string, v V) {
	if c.values == nil {
		c.values = map[string]V{}
	}
	c.values[key] = v
	c.touch(key)
	if len(c.order) > memCacheEntries {
		delete(c.values, c.order[0])
		c.order = c.order[1:]
	}
}

// retain drops every value whose key keep rejects.
func (c *memCache[V]) retain(keep func(key string) bool) {
	c.order = slices.DeleteFunc(c.order, func(key string) bool {
		if keep(key) {
			return false
		}
		delete(c.values, key)
		return true
	})
}

// keepLayouts carries laid-out text over a refresh for entries whose
// content did not change, so that the pane being read keeps its
// layout and with it the reading position.
func (st *memoriesState) keepLayouts(old, fresh *memory.Catalog) {
	before := map[string]memShown{}
	if old != nil {
		for _, e := range old.Entries {
			before[e.ID] = shownFrom(e)
		}
	}
	var same []string // key prefixes of unchanged entries
	if fresh != nil {
		for _, e := range fresh.Entries {
			if before[e.ID] == shownFrom(e) {
				same = append(same, e.ID+"|")
			}
		}
	}
	keep := func(key string) bool {
		return slices.ContainsFunc(same, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
	}
	st.rendered.retain(keep)
	st.plain.retain(keep)
	st.rawLines.retain(keep)
}

func (c *memCache[V]) touch(key string) {
	if i := slices.Index(c.order, key); i >= 0 {
		c.order = slices.Delete(c.order, i, i+1)
	}
	c.order = append(c.order, key)
}

// memoryRenderedMsg carries one finished Markdown rendering. lines is
// empty when glamour could not render the note.
type memoryRenderedMsg struct {
	gen   int // catalog generation; results for a replaced catalog are dropped
	key   string
	lines []string
}

func (m *appModel) markdownStyle() string {
	if m.lightTheme {
		return "light"
	}
	return "dark"
}

func (m *appModel) renderKey(id string, w int) string {
	return id + "|" + itoa(w) + "|" + m.markdownStyle()
}

// memRenderCmd returns the rendering the visible detail pane is
// waiting for, or nil. Only one runs at a time, so moving quickly
// through large notes does not pile up work: when it finishes, the
// note selected by then is rendered.
func (m *appModel) memRenderCmd() tea.Cmd {
	st := m.mem
	if st == nil || !st.open || st.raw || st.sourcesOpen || (!m.isWide() && !st.detailOpen) {
		return nil
	}
	e, ok := st.selectedEntry()
	if !ok {
		return nil
	}
	return m.memRenderCmdFor(e.ID, e.Text, m.memDetailWidth())
}

func (m *appModel) memRenderCmdFor(id, body string, w int) tea.Cmd {
	st := m.mem
	if st.renderPending || m.noColor || m.ascii || len(body) > maxRenderedNoteBytes || strings.TrimSpace(body) == "" {
		return nil
	}
	key := m.renderKey(id, w)
	if _, ok := st.rendered.get(key); ok {
		return nil
	}
	st.renderPending = true
	gen, style := st.catalogGen, m.markdownStyle()
	return func() tea.Msg {
		return memoryRenderedMsg{gen: gen, key: key, lines: renderMarkdown(body, w, style)}
	}
}

func (m *appModel) onMemoryRendered(msg memoryRenderedMsg) {
	st := m.mem
	if st == nil {
		return
	}
	st.renderPending = false
	if msg.gen != st.catalogGen {
		return
	}
	st.rendered.put(msg.key, msg.lines)
	m.keepReadingPosition(msg)
}

// keepReadingPosition moves the detail scroll in proportion when a
// rendering replaces the plain text being read: the two layouts have
// different line counts, so the same offset would show other text.
func (m *appModel) keepReadingPosition(msg memoryRenderedMsg) {
	st := m.mem
	e, ok := st.selectedEntry()
	if !ok || st.raw || len(msg.lines) == 0 || st.detailScroll <= st.bodyStart {
		return
	}
	w := m.memDetailWidth()
	if msg.key != m.renderKey(e.ID, w) {
		return
	}
	if plain, ok := st.plain.get(e.ID + "|" + itoa(w)); ok && len(plain) > 0 {
		st.detailScroll = st.bodyStart + (st.detailScroll-st.bodyStart)*len(msg.lines)/len(plain)
	}
}

// memDetailWidth is the width the detail pane is drawn at.
func (m *appModel) memDetailWidth() int {
	w, _, _, _ := m.viewport()
	if !m.isWide() {
		return w
	}
	_, detailW := memSplit(w)
	return detailW - 2
}

// renderMarkdown renders sanitized Markdown to lines no wider than w.
// Source text is sanitized before glamour ever sees it, including
// entity-encoded controls glamour would otherwise decode.
func renderMarkdown(body string, w int, style string) []string {
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(style),
		glamour.WithWordWrap(max(1, w)),
	)
	if err != nil {
		return nil
	}
	rendered, err := renderer.Render(escapeForGlamour(expandTabs(sanitizeText(body))))
	if err != nil || rendered == "" {
		return nil
	}
	lines := strings.Split(strings.Trim(rendered, "\n"), "\n")
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = ansi.Truncate(l, w, "")
		}
	}
	return lines
}
