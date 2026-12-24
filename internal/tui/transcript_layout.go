package tui

import (
	"sort"

	"github.com/juanrubio/trailmark/internal/index"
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
	expanded                       bool
}

type transcriptBlock struct {
	entry transcriptEntry
	lines []string // the first without its selection marker
}

// transcriptCache keeps each loaded message wrapped, so a frame wraps
// only what changed. Entries are compared on every use, so nothing has
// to remember to invalidate them.
type transcriptCache struct {
	style  transcriptStyle
	blocks map[int]transcriptBlock // by seq
}

// transcriptLayout is where each loaded message falls in the rendered
// transcript.
type transcriptLayout struct {
	blocks     [][]string
	start      []int // first line of each block; one extra for the total
	cursor     int
	marker     string // drawn before the selected block
	cursorLine int
}

func (l transcriptLayout) total() int { return l.start[len(l.blocks)] }

// lines returns the rendered lines from..to.
func (l transcriptLayout) lines(from, to int) []string {
	out := make([]string, 0, max(0, to-from))
	i := sort.Search(len(l.blocks), func(i int) bool { return l.start[i+1] > from })
	for ; i < len(l.blocks) && l.start[i] < to; i++ {
		for j := max(0, from-l.start[i]); j < len(l.blocks[i]) && l.start[i]+j < to; j++ {
			line := l.blocks[i][j]
			if j == 0 && l.marker != "" {
				marker := "  "
				if i == l.cursor {
					marker = l.marker
				}
				line = marker + line
			}
			out = append(out, line)
		}
	}
	return out
}

// layoutTranscript places the loaded messages at width w.
func (m *appModel) layoutTranscript(t *transcriptState, w int) transcriptLayout {
	if len(t.msgs) == 0 {
		return transcriptLayout{blocks: [][]string{{"Transcript unavailable."}}, start: []int{0, 1}}
	}
	style := transcriptStyle{width: w, theme: m.themeName, light: m.lightTheme, noColor: m.noColor, ascii: m.ascii}
	if t.layout == nil || t.layout.style != style || len(t.layout.blocks) > 2*maxLoadedMessages {
		t.layout = &transcriptCache{style: style, blocks: map[int]transcriptBlock{}}
	}
	matched := make(map[int]bool, len(t.matches))
	for _, seq := range t.matches {
		matched[seq] = true
	}
	l := transcriptLayout{blocks: make([][]string, len(t.msgs)), start: make([]int, len(t.msgs)+1), cursor: t.cursor, marker: m.styles().accent.Render(m.selectionMarker())}
	for i, msg := range t.msgs {
		entry := transcriptEntry{role: msg.Role, kind: msg.Kind, text: msg.Text, expanded: t.expandAll || t.expanded[msg.Seq]}
		if msg.Timestamp != nil {
			entry.when = " · " + msg.Timestamp.Format("Mon 02 Jan 15:04")
		}
		if matched[msg.Seq] {
			entry.marked = t.marked[msg.Seq]
		}
		block, ok := t.layout.blocks[msg.Seq]
		if !ok || block.entry != entry {
			block = transcriptBlock{entry: entry, lines: m.messageLines(msg, entry, w)}
			t.layout.blocks[msg.Seq] = block
		}
		l.blocks[i] = block.lines
		l.start[i+1] = l.start[i] + len(block.lines)
		if i == t.cursor {
			l.cursorLine = l.start[i]
		}
	}
	return l
}

// messageLines renders one message: a collapsed line for tool
// activity, or its heading, wrapped text, and a rule.
func (m *appModel) messageLines(msg index.TranscriptMessage, entry transcriptEntry, w int) []string {
	if msg.Kind != "message" && !entry.expanded {
		first := oneLine(firstLine(msg.Text))
		return []string{m.styles().muted.Render("▸ " + roleLabel(msg) + entry.when + "  " + truncate(first, w-12))}
	}
	lines := []string{m.styles().accent.Render(roleLabel(msg)) + m.styles().muted.Render(entry.when)}
	body := wrapTranscript(sanitizeText(msg.Text), w-2)
	if entry.marked != "" {
		body = markLines(body, entry.marked, m.styles().match)
	}
	for _, line := range body {
		lines = append(lines, "  "+line)
	}
	return append(lines, "", m.rule(w))
}
