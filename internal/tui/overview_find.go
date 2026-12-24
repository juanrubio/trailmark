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
)

type overviewMatchPart struct{ line, start, end int }
type overviewMatch struct {
	line  int
	parts []overviewMatchPart
}
type overviewFindBlock struct {
	source             string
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
	lines   []string // the rendered text, before highlighting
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

// Find visible text only. Slice the styled source by terminal cells when
// inserting highlights, so ANSI attributes never become searchable text.
// Only the lines about to be shown are highlighted.
func (m *appModel) applyOverviewFind(lines []string, blocks []overviewFindBlock, height int) []string {
	f := &m.overviewFind
	f.matches = nil
	if f.query == "" {
		f.current = 0
		f.reveal = false
		f.cache = overviewFindCache{}
		return lines
	}
	c := &f.cache
	if c.query != f.query || !slices.Equal(c.lines, lines) || !slices.Equal(c.blocks, blocks) {
		*c = overviewFindCache{query: f.query, lines: slices.Clone(lines), blocks: slices.Clone(blocks), matches: findOverviewMatches(lines, blocks, f.query)}
	}
	f.matches = c.matches
	if len(f.matches) == 0 {
		f.current = 0
		f.reveal = false
		return lines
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
	// The caller shows height lines from the clamped scroll, except
	// that it may still move to the work section afterwards.
	from := scrollStart(len(lines), m.overviewScroll, height)
	to := from + height
	if m.workReveal {
		from, to = 0, len(lines)
	}
	m.highlightOverviewMatches(lines, from, to)
	return lines
}

// highlightOverviewMatches styles the match parts on lines from..to.
// Each line is put together once from the original: cutting a line that
// was already highlighted repeats its escape codes, which grows
// exponentially with the matches on it.
func (m *appModel) highlightOverviewMatches(lines []string, from, to int) {
	f := &m.overviewFind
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
	for n, on := range marks {
		sort.Slice(on, func(i, j int) bool { return on[i].start < on[j].start })
		line := lines[n]
		plain := []rune(ansi.Strip(line))
		var b strings.Builder
		at, runes := 0, 0 // where the line is copied to, in cells and runes
		for _, mk := range on {
			start := at + lipgloss.Width(string(plain[runes:mk.start]))
			style := m.styles().match
			if mk.current {
				style = style.Underline(true)
			}
			text := string(plain[mk.start:mk.end])
			b.WriteString(ansi.Cut(line, at, start))
			b.WriteString(style.Render(text))
			at, runes = start+lipgloss.Width(text), mk.end
		}
		b.WriteString(ansi.Cut(line, at, lipgloss.Width(line)))
		lines[n] = b.String()
	}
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
	lower := strings.Map(unicode.ToLower, source)
	segments := blockSegments(lines, block, source)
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
