package tui

import (
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/markdown"
)

// transcriptStyle is what the lines of every message depend on.
type transcriptStyle struct {
	width                 int
	theme                 string
	light, noColor, ascii bool
}

// transcriptEntry is what the lines of one message depend on, besides
// the style.
type transcriptEntry struct {
	role, kind, text, when, marked string
	expanded, source               bool
}

// transcriptBlock is one message, laid out but not painted.
type transcriptBlock struct {
	entry transcriptEntry
	head  string           // the first line, without its selection marker
	note  string           // the second line, if the text is not formatted
	body  *markdown.Layout // nil for a collapsed one
	marks []markdown.Range // the matches, as positions in its text
}

// top counts the rows above the text.
func (b *transcriptBlock) top() int {
	if b.note != "" {
		return 2
	}
	return 1
}

// rows counts those, the text, a blank line, and a rule.
func (b *transcriptBlock) rows() int {
	if b.body == nil {
		return 1
	}
	return b.top() + len(b.body.Lines) + 2
}

// matchRow is the row on which the nth match starts.
func (b *transcriptBlock) matchRow(nth int) int {
	if b.body == nil || nth < 0 || nth >= len(b.marks) {
		return 0
	}
	if rows := b.body.Rows(b.marks[nth]); len(rows) > 0 {
		return rows[0] + b.top()
	}
	return 0
}

// transcriptCache keeps each loaded message laid out, so a frame lays
// out only what changed. Entries are compared on every use, so nothing
// has to remember to invalidate them.
type transcriptCache struct {
	style  transcriptStyle
	blocks map[int]*transcriptBlock // by seq
}

// transcriptLayout is where each loaded message falls in the rendered
// transcript.
type transcriptLayout struct {
	m          *appModel
	w          int
	blocks     []*transcriptBlock
	start      []int // first line of each block; one extra for the total
	cursor     int
	cursorLine int
}

func (l transcriptLayout) total() int { return l.start[len(l.blocks)] }

// at finds the block that a line falls in.
func (l transcriptLayout) at(line int) int {
	return sort.Search(len(l.blocks), func(i int) bool { return l.start[i+1] > line })
}

// lines paints the lines from..to.
func (l transcriptLayout) lines(from, to int) []string {
	out := make([]string, 0, max(0, to-from))
	for i := l.at(from); i < len(l.blocks) && l.start[i] < to; i++ {
		b := l.blocks[i]
		for j := max(0, from-l.start[i]); j < b.rows() && l.start[i]+j < to; j++ {
			out = append(out, l.line(b, i == l.cursor, j))
		}
	}
	return out
}

func (l transcriptLayout) line(b *transcriptBlock, selected bool, row int) string {
	switch {
	case row == 0 && selected:
		return l.m.styles().accent.Render(l.m.selectionMarker()) + b.head
	case row == 0:
		return "  " + b.head
	case row < b.top():
		return "  " + b.note
	case row < b.top()+len(b.body.Lines):
		return "  " + l.m.paintLine(b.body.Row(row-b.top()).Mark(b.marks))
	case row == b.top()+len(b.body.Lines):
		return ""
	}
	return l.m.rule(l.w)
}

// layoutTranscript places the loaded messages at width w.
func (m *appModel) layoutTranscript(t *transcriptState, w int) transcriptLayout {
	l := transcriptLayout{m: m, w: w, blocks: make([]*transcriptBlock, len(t.msgs)), start: make([]int, len(t.msgs)+1), cursor: t.cursor}
	if len(t.msgs) == 0 {
		l.blocks, l.start, l.cursor = []*transcriptBlock{{head: "Transcript unavailable."}}, []int{0, 1}, -1
		return l
	}
	style := transcriptStyle{width: w, theme: m.themeName, light: m.lightTheme, noColor: m.noColor, ascii: m.ascii}
	if t.layout == nil || t.layout.style != style || len(t.layout.blocks) > 2*maxLoadedMessages {
		t.layout = &transcriptCache{style: style, blocks: map[int]*transcriptBlock{}}
	}
	matched := make(map[int]bool, len(t.matches))
	for _, seq := range t.matches {
		matched[seq] = true
	}
	var missing []func()
	st := m.styles()
	for i, msg := range t.msgs {
		entry := transcriptEntry{role: msg.Role, kind: msg.Kind, text: msg.Text, expanded: t.expandAll || t.expanded[msg.Seq], source: m.showSource}
		if msg.Timestamp != nil {
			entry.when = " · " + msg.Timestamp.Format("Mon 02 Jan 15:04")
		}
		if matched[msg.Seq] {
			entry.marked = t.marked[msg.Seq]
		}
		block, ok := t.layout.blocks[msg.Seq]
		if !ok || block.entry != entry {
			block = &transcriptBlock{entry: entry}
			t.layout.blocks[msg.Seq] = block
			missing = append(missing, func() { m.layoutMessage(block, st, msg, w) })
		}
		l.blocks[i] = block
	}
	inParallel(missing)
	for i, block := range l.blocks {
		l.start[i+1] = l.start[i] + block.rows()
		if i == t.cursor {
			l.cursorLine = l.start[i]
		}
	}
	return l
}

// inParallel runs independent tasks on the available processors and
// waits for all of them. Opening a long transcript formats hundreds of
// messages at once.
func inParallel(tasks []func()) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(len(tasks), runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := next.Add(1) - 1; int(i) < len(tasks); i = next.Add(1) - 1 {
				tasks[i]()
			}
		})
	}
	wg.Wait()
}

// layoutMessage lays out one message: a collapsed line for tool
// activity, or its heading and text. Several run at the same time, so
// it changes only its block.
func (m *appModel) layoutMessage(b *transcriptBlock, st themeStyles, msg index.TranscriptMessage, w int) {
	entry := b.entry
	if msg.Kind != "message" && !entry.expanded {
		first := oneLine(firstLine(msg.Text))
		b.head = st.muted.Render("▸ " + roleLabel(msg) + entry.when + "  " + truncate(first, w-12))
		return
	}
	text := sanitizeText(msg.Text)
	b.marks = matchRanges(entry.marked, text)
	note := ""
	if msg.Kind != "message" || entry.source {
		b.body = markdown.Source(text, w-2)
	} else {
		b.body = m.formatMessage(text, w-2, msg.Role != "assistant")
		if note = notFormatted(b.body); !b.body.Shows(b.marks) {
			b.body = markdown.Source(text, w-2)
			note = "Not formatted: a match is in the marks"
		}
	}
	b.head = st.accent.Render(roleLabel(msg)) + st.muted.Render(entry.when)
	if note != "" {
		b.note = st.muted.Render(truncate(note, w-2))
	}
}

// matchRanges are the matches of a marked message as positions in its
// text.
func matchRanges(marked, text string) []markdown.Range {
	if marked == "" {
		return nil
	}
	parts := strings.Split(sanitizeText(marked), index.MatchStart)
	var plain strings.Builder
	plain.WriteString(strings.ReplaceAll(parts[0], index.MatchEnd, ""))
	var ranges []markdown.Range
	for _, part := range parts[1:] {
		match, rest, _ := strings.Cut(part, index.MatchEnd)
		ranges = append(ranges, markdown.Range{Start: plain.Len(), End: plain.Len() + len(match)})
		plain.WriteString(match)
		plain.WriteString(strings.ReplaceAll(rest, index.MatchEnd, ""))
	}
	if plain.String() != text {
		return nil // marks of another text would be in the wrong places
	}
	return ranges
}

// keepTranscriptTop makes a change to how messages are shown and scrolls
// so that the text at the top of the screen is there again.
func (m *appModel) keepTranscriptTop(t *transcriptState, change func()) {
	w, h, _, _ := m.viewport()
	height := m.transcriptBodyHeight(t, w, h)
	before := m.layoutTranscript(t, w)
	top := scrollStart(before.total(), scrollStart(before.total(), before.cursorLine-height/2, height)+t.lineScroll, height)
	i := before.at(top)
	change()
	if i >= len(before.blocks) {
		return
	}
	after := m.layoutTranscript(t, w)
	old, block, row := before.blocks[i], after.blocks[i], top-before.start[i]
	switch {
	case row == 0 || old.body == nil || block.body == nil:
	case row < old.top()+len(old.body.Lines):
		row = block.body.RowAt(old.body.OffsetAt(row-old.top())) + block.top()
	default: // below the text
		row = block.rows() - (old.rows() - row)
	}
	height = m.transcriptBodyHeight(t, w, h)
	base := scrollStart(after.total(), after.cursorLine-height/2, height)
	t.lineScroll = scrollStart(after.total(), after.start[i]+row, height) - base
}
