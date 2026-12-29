package tui

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/juanrubio/trailmark/internal/index"
)

// Ⱥ and İ change length in bytes when lowered; the rest covers wide
// runes, tabs, indentation, and tokens longer than a line.
const awkwardText = "Ⱥpple İstanbul ȺȺ upload UPLOAD uploadupload\n\n\tindented 部署部署 upload\n" +
	"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa upload the result, then upload the next one"

// findInputs builds lines and blocks the way renderOverview does:
// styled text, a ruled block with a prefix, and lines of no block.
func findInputs(m *appModel, w int) (lines []string, blocks []overviewFindBlock) {
	add := func(source string, rendered []string, prefix int) {
		blocks = append(blocks, overviewFindBlock{source: source, start: len(lines), end: len(lines) + len(rendered), prefix: prefix})
		lines = append(lines, rendered...)
	}
	purpose := "Upload the Ⱥ report"
	add(purpose, strings.Split(m.styles().purpose.Render(strings.Join(wrap(purpose, w), "\n")), "\n"), 0)
	lines = append(lines, "", m.styles().muted.Render("Directory upload"))
	dir := "/home/dev/upload/" + strings.Repeat("ȺȺ/upload-", 4)
	var ruled []string
	for _, line := range wrapPreserve(dir, max(1, w-2)) {
		ruled = append(ruled, m.styles().rule.Render("│ ")+m.styles().path.Render(line))
	}
	add(dir, ruled, 2)
	request := expandTabs(strings.Repeat(awkwardText+"\n", 3))
	add(request, wrap(request, w), 0)
	reply := expandTabs(awkwardText)
	add("Agent reported: "+reply, wrap(m.styles().gold.Render("Agent reported:")+" "+reply, w), 0)
	return lines, blocks
}

// screen is what a styled line looks like: each character with the
// style it is drawn in.
func screen(lines []string) []string {
	var out []string
	for _, line := range lines {
		var b strings.Builder
		style := map[string]string{}
		for i := 0; i < len(line); {
			if m := sgr.FindStringSubmatch(line[i:]); m != nil {
				applySGR(style, m[1])
				i += len(m[0])
				continue
			}
			r, size := utf8.DecodeRuneInString(line[i:])
			fmt.Fprint(&b, string(r), style)
			i += size
		}
		out = append(out, b.String())
	}
	return out
}

var sgr = regexp.MustCompile("^\x1b\\[([0-9;]*)m")

func applySGR(style map[string]string, params string) {
	p := strings.Split(params, ";")
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "", "0":
			clear(style)
		case "38", "48":
			n := 3 // 38;5;n
			if i+1 < len(p) && p[i+1] == "2" {
				n = 5 // 38;2;r;g;b
			}
			style[p[i]] = strings.Join(p[i:min(len(p), i+n)], ";")
			i += n - 1
		default:
			style[p[i]] = "on"
		}
	}
}

// The full search rewrote a line once per match, each time repeating
// the escape codes so far, so its output grew exponentially.
func TestManyMatchesOnALineStaySmall(t *testing.T) {
	m := testModel(t)
	m.overviewFind.query = "a"
	line := m.styles().purpose.Render(strings.Repeat("a ", 60))
	out := m.findAndHighlight([]string{line}, nil, 5)
	if len(out[0]) > 20_000 {
		t.Fatalf("%d bytes for 60 matches", len(out[0]))
	}
	want := m.styles().match.Render("a")
	cell := screen([]string{want})[0]
	if got := strings.Count(screen(out)[0], cell); got != 59 { // the current one is underlined
		t.Errorf("%d of 59 other matches highlighted", got)
	}
}

func TestOverviewFindMatchesFullSearch(t *testing.T) {
	m := testModel(t)
	queries := []string{"", "upload", "UPLOAD", "u", "a", "aaaaaaaaaaaa", "ⱥ", "Ⱥpple", "istanbul", "部署", "the next", "result, then upload", "agent reported: ⱥ", "absent", "  "}
	for _, w := range []int{12, 40, 76, 190} {
		for _, query := range queries {
			// The full search cannot highlight a wide line of them.
			if (query == "a" || query == "u") && w > 12 {
				continue
			}
			for _, scroll := range []int{0, 5, 100000} {
				for _, current := range []int{1, -1} {
					for _, reveal := range []bool{false, true} {
						const h = 9
						run := func(find func([]string, []overviewFindBlock, int) []string) ([]string, overviewFindState, int) {
							f := &m.overviewFind
							f.query, f.current, f.reveal = query, current, reveal
							m.overviewScroll = scroll
							lines, blocks := findInputs(m, w)
							out := find(lines, blocks, h)
							from := scrollStart(len(out), m.overviewScroll, h)
							state := *f
							state.cache = overviewFindCache{}
							return out[from:min(len(out), from+h)], state, m.overviewScroll
						}
						wantView, wantFind, wantScroll := run(m.fullOverviewFind)
						gotView, gotFind, gotScroll := run(m.findAndHighlight)
						if !slices.Equal(screen(gotView), screen(wantView)) || gotScroll != wantScroll || !reflect.DeepEqual(gotFind, wantFind) {
							t.Fatalf("w=%d query=%q scroll=%d current=%d reveal=%v: scroll %d/%d, %d/%d matches\n%q\nwant\n%q", w, query, scroll, current, reveal, gotScroll, wantScroll, len(gotFind.matches), len(wantFind.matches), gotView, wantView)
						}
					}
				}
			}
		}
	}
}

// findAndHighlight does what renderOverview does with its lines.
func (m *appModel) findAndHighlight(lines []string, blocks []overviewFindBlock, height int) []string {
	m.applyOverviewFind(lines, blocks, height)
	from := scrollStart(len(lines), m.overviewScroll, height)
	m.highlightOverviewMatches(lines, from, min(len(lines), from+height))
	return lines
}

// prose is n bytes of synthetic paragraphs.
func prose(n int) string {
	const sentence = "The synthetic worker retries each upload and records the deployment result. "
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		b.WriteString(sentence)
		if i%8 == 7 {
			b.WriteString("\n\n")
		}
	}
	return b.String()[:n]
}

func benchModel(b *testing.B, deps dataDeps, rows []index.SessionRow) *appModel {
	b.Helper()
	m := newModel(context.Background(), deps, nil, "", "/home/dev", rows)
	m.now = func() time.Time { return testNow }
	m.windowDays, m.manualWindow = 0, true
	m.width, m.height = 120, 40
	return m
}

func benchKeys(b *testing.B, m *appModel, first, second string) {
	b.Helper()
	a, z := key(first), key(second)
	m.View()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			m.Update(a)
		} else {
			m.Update(z)
		}
		m.View()
	}
}

// BenchmarkOverviewFind measures one scroll key and the frame after it
// over a long request, without and with a find.
func BenchmarkOverviewFind(b *testing.B) {
	for _, size := range []int{20_000, 100_000, 400_000} {
		for _, query := range []string{"", "upload"} {
			b.Run(strconv.Itoa(size/1000)+"KB/find="+query, func(b *testing.B) {
				request := prose(size)
				deps := dataDeps{overview: func(context.Context, string) (*index.Overview, error) {
					return &index.Overview{InitialRequest: request}, nil
				}}
				m := benchModel(b, deps, manySessions(1))
				m.refreshDetail()
				m.overviewOpen, m.focus = true, focusOverview
				m.overviewFind = overviewFindState{source: m.sessions[0].SourcePath, query: query}
				benchKeys(b, m, "j", "k")
			})
		}
	}
}

func (m *appModel) fullOverviewFind(lines []string, blocks []overviewFindBlock, height int) []string {
	f := &m.overviewFind
	f.matches = nil
	needle := []rune(strings.Map(unicode.ToLower, f.query))
	if len(needle) == 0 {
		f.current = 0
		f.reveal = false
		return lines
	}
	covered := make([]bool, len(lines))
	for _, block := range blocks {
		for i := block.start; i < block.end; i++ {
			covered[i] = true
		}
	}
	for i, line := range lines {
		if !covered[i] {
			blocks = append(blocks, overviewFindBlock{source: ansi.Strip(line), start: i, end: i + 1})
		}
	}
	for _, block := range blocks {
		source := []rune(block.source)
		lower := []rune(strings.Map(unicode.ToLower, block.source))
		type segment struct{ line, offset, length, prefix int }
		var segments []segment
		offset := 0
		for line := block.start; line < block.end; line++ {
			visible := []rune(ansi.Strip(lines[line]))
			prefix := min(block.prefix, len(visible))
			visible = visible[prefix:]
			at := strings.Index(string(source[offset:]), string(visible))
			if at < 0 {
				continue
			}
			offset += len([]rune(string(source[offset:])[:at]))
			segments = append(segments, segment{line, offset, len(visible), prefix})
			offset += len(visible)
		}
		for i := 0; i+len(needle) <= len(lower); i++ {
			if string(lower[i:i+len(needle)]) != string(needle) {
				continue
			}
			hit := overviewMatch{}
			for _, segment := range segments {
				start, end := max(i, segment.offset), min(i+len(needle), segment.offset+segment.length)
				if start < end {
					hit.parts = append(hit.parts, overviewMatchPart{segment.line, start - segment.offset + segment.prefix, end - segment.offset + segment.prefix})
				}
			}
			if len(hit.parts) > 0 {
				hit.line = hit.parts[0].line
				f.matches = append(f.matches, hit)
			}
			i += len(needle) - 1
		}
	}
	sort.SliceStable(f.matches, func(i, j int) bool {
		a, b := f.matches[i].parts[0], f.matches[j].parts[0]
		if a.line != b.line {
			return a.line < b.line
		}
		return a.start < b.start
	})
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
	for i := len(f.matches) - 1; i >= 0; i-- {
		for j := len(f.matches[i].parts) - 1; j >= 0; j-- {
			hit := f.matches[i].parts[j]
			plain := []rune(ansi.Strip(lines[hit.line]))
			start := lipgloss.Width(string(plain[:hit.start]))
			end := lipgloss.Width(string(plain[:hit.end]))
			style := m.styles().match
			if i == f.current {
				style = style.Underline(true)
			}
			codes := newInk(style)
			line := lines[hit.line]
			lines[hit.line] = ansi.Cut(line, 0, start) + codes.on + string(plain[hit.start:hit.end]) + codes.off + ansi.Cut(line, end, lipgloss.Width(line))
		}
	}
	return lines
}
