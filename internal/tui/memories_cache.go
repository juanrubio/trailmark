package tui

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/juanrubio/trailmark/internal/markdown"
	"github.com/juanrubio/trailmark/internal/memory"
)

// memCacheEntries bounds each cache of laid-out note text. One note at
// the 2 MiB read cap is tens of thousands of lines.
const memCacheEntries = 8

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
	st.bodies.retain(keep)
	st.rawLines.retain(keep)
}

func (c *memCache[V]) touch(key string) {
	if i := slices.Index(c.order, key); i >= 0 {
		c.order = slices.Delete(c.order, i, i+1)
	}
	c.order = append(c.order, key)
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

// memBody is the formatted text of a note. Callers must not modify it.
func (m *appModel) memBody(e memory.Entry, w int) *markdown.Layout {
	st, keep := m.mem, m.keepMarks()
	key := e.ID + "|" + itoa(w) + "|" + strconv.FormatBool(keep)
	body, ok := st.bodies.get(key)
	if !ok {
		// Lines of a paragraph are joined: notes are often wrapped at
		// some width of their own.
		body = markdown.Format(sanitizeText(e.Text), markdown.Options{Width: w, Prose: proseWidth, Keep: keep, Join: true})
		st.bodies.put(key, body)
	}
	return body
}

// toggleMemSource switches between the formatted note and its source.
// The text at the top of the pane stays there.
func (m *appModel) toggleMemSource() {
	st := m.mem
	e, ok := st.selectedEntry()
	top := st.detailScroll - st.bodyStart
	st.raw = !st.raw
	if !ok || top < 0 {
		return // the details above the text are the same in both
	}
	w := m.memDetailWidth()
	body, source := m.memBody(e, w), m.memWrappedRaw(e, w)
	text := sanitizeText(e.Text)
	first := e.TextLine // the source line on which the text starts
	if first == 0 {
		first = e.StartLine
	}
	row := 0
	if st.raw {
		line := first + strings.Count(text[:body.OffsetAt(top)], "\n")
		row = sort.Search(len(source), func(i int) bool { return source[i].src >= line })
	} else {
		line := first
		if top < len(source) {
			line = source[top].src
		} else if len(source) > 0 {
			line = source[len(source)-1].src
		}
		row = body.RowAt(lineOffset(text, line-first))
	}
	m.memDetailLines(e, w) // where the body starts now
	st.detailScroll = st.bodyStart + row
}

// lineOffset is where the nth line of a text starts, counted from 0.
func lineOffset(text string, n int) int {
	at := 0
	for ; n > 0; n-- {
		next := strings.IndexByte(text[at:], '\n')
		if next < 0 {
			return len(text)
		}
		at += next + 1
	}
	return at
}
