package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/markdown"
)

type overviewMatchPart struct{ line, start, end int }
type overviewMatch struct {
	line  int
	parts []overviewMatchPart
}
type overviewFindBlock struct {
	source             string
	text               *overviewText // instead of source
	start, end, prefix int
}
type overviewFindState struct {
	source, query, draft string
	editing, reveal      bool
	matches              []overviewMatch
	current              int
	cache                overviewFindCache
}

// overviewFindCache keeps the matches of one search, so a frame that
// shows the same text at the same width does not search it again.
type overviewFindCache struct {
	query   string
	lines   []string // what is shown, before highlighting
	blocks  []overviewFindBlock
	matches []overviewMatch
}

func (m *appModel) onOverviewFindInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := &m.overviewFind
	switch msg.String() {
	case "esc":
		f.editing = false
		f.draft = f.query
	case "enter":
		f.query = f.draft
		f.editing = false
		f.current = 0
		f.reveal = true
		m.normalizeOverviewScroll()
	case "backspace":
		r := []rune(f.draft)
		if len(r) > 0 {
			f.draft = string(r[:len(r)-1])
		}
	default:
		if msg.Text != "" {
			f.draft += msg.Text
		}
	}
	return m, nil
}

func (m *appModel) stepOverviewFind(forward bool) {
	m.normalizeOverviewScroll()
	f := &m.overviewFind
	if len(f.matches) == 0 {
		return
	}
	delta := -1
	if forward {
		delta = 1
	}
	f.current = (f.current + delta + len(f.matches)) % len(f.matches)
	f.reveal = true
	m.normalizeOverviewScroll()
}

func (m *appModel) overviewFindFooter() string {
	f := &m.overviewFind
	if f.editing {
		return "Find in overview: " + oneLine(f.draft) + "_  (Enter apply · Esc cancel)"
	}
	query := oneLine(f.query)
	if query == "" {
		return ""
	}
	if len(f.matches) == 0 {
		return "No matches in overview: " + query
	}
	return fmt.Sprintf("Overview match %d of %d · %s", f.current+1, len(f.matches), query)
}

// applyOverviewFind finds the matches in what is shown, which excludes
// escape codes, and scrolls to the current one if it must be revealed.
func (m *appModel) applyOverviewFind(lines []string, blocks []overviewFindBlock, height int) {
	f := &m.overviewFind
	f.matches = nil
	if f.query == "" {
		f.current = 0
		f.reveal = false
		f.cache = overviewFindCache{}
		return
	}
	c := &f.cache
	if c.query != f.query || !slices.Equal(c.lines, lines) || !slices.Equal(c.blocks, blocks) {
		*c = overviewFindCache{query: f.query, lines: slices.Clone(lines), blocks: slices.Clone(blocks), matches: findOverviewMatches(lines, blocks, f.query)}
	}
	f.matches = c.matches
	if len(f.matches) == 0 {
		f.current = 0
		f.reveal = false
		return
	}
	f.current = max(0, min(f.current, len(f.matches)-1))
	if f.reveal {
		target := f.matches[f.current].line
		if target < m.overviewScroll {
			m.overviewScroll = target
		}
		if target >= m.overviewScroll+height {
			m.overviewScroll = target - height + 1
		}
		f.reveal = false
	}
}

// highlightOverviewMatches styles the match parts on lines from..to,
// cutting the painted lines by cells.
// Each line is put together once from the original: cutting a line that
// was already highlighted repeats its escape codes, which grows
// exponentially with the matches on it.
func (m *appModel) highlightOverviewMatches(lines []string, from, to int) {
	f := &m.overviewFind
	if len(f.matches) == 0 {
		return
	}
	// A match spans at most as many lines as it has characters.
	reach := utf8.RuneCountInString(f.query)
	first := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].line >= from-reach })
	type mark struct {
		start, end int
		current    bool
	}
	marks := map[int][]mark{}
	for i := first; i < len(f.matches) && f.matches[i].line < to; i++ {
		for _, part := range f.matches[i].parts {
			if part.line >= from && part.line < to {
				marks[part.line] = append(marks[part.line], mark{part.start, part.end, i == f.current})
			}
		}
	}
	// Rendering the text itself would leave gaps at its spaces.
	match, current := newInk(m.styles().match), newInk(m.styles().match.Underline(true))
	for n, on := range marks {
		sort.Slice(on, func(i, j int) bool { return on[i].start < on[j].start })
		line := lines[n]
		plain := ansi.Strip(line)
		offsets := runeOffsets(plain)
		var b strings.Builder
		at, done := 0, 0 // where the line is copied to, in cells and bytes
		for _, mk := range on {
			from, to := markdown.Whole(plain, offsets[mk.start], offsets[mk.end])
			if from < done {
				continue // the same character as the match before
			}
			start := at + lipgloss.Width(plain[done:from])
			codes := match
			if mk.current {
				codes = current
			}
			text := plain[from:to]
			b.WriteString(ansi.Cut(line, at, start))
			b.WriteString(codes.on + text + codes.off)
			at, done = start+lipgloss.Width(text), to
		}
		b.WriteString(ansi.Cut(line, at, lipgloss.Width(line)))
		lines[n] = b.String()
	}
}

// runeOffsets is where each rune of s starts, and where s ends.
func runeOffsets(s string) []int {
	offsets := make([]int, 0, len(s)+1)
	for i := range s {
		offsets = append(offsets, i)
	}
	return append(offsets, len(s))
}

// findSegment is the part of a block's source shown on one line, in
// runes, after that line's prefix.
type findSegment struct{ line, offset, length, prefix int }

// findOverviewMatches returns the case-insensitive matches of query in
// reading order. It passes over each block once.
func findOverviewMatches(lines []string, blocks []overviewFindBlock, query string) []overviewMatch {
	// Lowering rune by rune keeps rune positions, though not byte
	// positions, the same as in the original text.
	needle := strings.Map(unicode.ToLower, query)
	covered := make([]bool, len(lines))
	for _, block := range blocks {
		for i := block.start; i < block.end; i++ {
			covered[i] = true
		}
	}
	all := slices.Clone(blocks)
	for i, line := range lines {
		if !covered[i] {
			all = append(all, overviewFindBlock{source: ansi.Strip(line), start: i, end: i + 1})
		}
	}
	var matches []overviewMatch
	for _, block := range all {
		matches = appendBlockMatches(matches, lines, block, needle)
	}
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i].parts[0], matches[j].parts[0]
		if a.line != b.line {
			return a.line < b.line
		}
		return a.start < b.start
	})
	return matches
}

// blockSegments locates each line of a block in its source.
func blockSegments(lines []string, block overviewFindBlock, source string) []findSegment {
	var segments []findSegment
	offset, runes := 0, 0 // the same position in bytes and in runes
	for line := block.start; line < block.end; line++ {
		visible := ansi.Strip(lines[line])
		prefix := 0
		for prefix < block.prefix && visible != "" {
			_, size := utf8.DecodeRuneInString(visible)
			visible = visible[size:]
			prefix++
		}
		at := strings.Index(source[offset:], visible)
		if at < 0 {
			continue
		}
		runes += utf8.RuneCountInString(source[offset : offset+at])
		length := utf8.RuneCountInString(visible)
		segments = append(segments, findSegment{line, runes, length, prefix})
		offset += at + len(visible)
		runes += length
	}
	return segments
}

func appendBlockMatches(matches []overviewMatch, lines []string, block overviewFindBlock, needle string) []overviewMatch {
	source := string([]rune(block.source)) // invalid bytes become one rune each
	var segments []findSegment
	if block.text != nil {
		source, segments = block.text.findable()
		segments = slices.Clone(segments)
		for i := range segments {
			segments[i].line += block.start
		}
	} else {
		segments = blockSegments(lines, block, source)
	}
	lower := strings.Map(unicode.ToLower, source)
	length := utf8.RuneCountInString(needle)
	first := 0        // earliest segment a later match can still reach
	at, runes := 0, 0 // position in lower, in bytes and in runes
	for {
		next := strings.Index(lower[at:], needle)
		if next < 0 {
			return matches
		}
		start := runes + utf8.RuneCountInString(lower[at:at+next])
		at, runes = at+next+len(needle), start+length
		for first < len(segments) && segments[first].offset+segments[first].length <= start {
			first++
		}
		hit := overviewMatch{}
		for _, s := range segments[first:] {
			if s.offset >= start+length {
				break
			}
			from, to := max(start, s.offset), min(start+length, s.offset+s.length)
			if from < to {
				hit.parts = append(hit.parts, overviewMatchPart{s.line, from - s.offset + s.prefix, to - s.offset + s.prefix})
			}
		}
		if len(hit.parts) > 0 {
			hit.line = hit.parts[0].line
			matches = append(matches, hit)
		}
	}
}
