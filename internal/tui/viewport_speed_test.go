package tui

// The full layouts here are the code from before only the visible part
// was built, kept to compare against.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/markdown"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestViewportTranscriptMatchesFullLayout(t *testing.T) {
	m := testModel(t)
	var msgs []index.TranscriptMessage
	for i := range 14 {
		msg := index.TranscriptMessage{Seq: i, Kind: "message", Role: []string{"user", "assistant"}[i%2], Text: strings.Repeat(awkwardText+"\n", i%3+1), Timestamp: at(15, 10)}
		if i%4 == 3 {
			msg.Kind, msg.Timestamp = "tool_output", nil
		}
		msgs = append(msgs, msg)
	}
	tr := &transcriptState{row: m.sessions[0], msgs: msgs, total: len(msgs), expanded: map[int]bool{}}
	m.transcript = tr
	marked := func(seq int) string {
		return strings.ReplaceAll(sanitizeText(msgs[seq].Text), "upload", index.MatchStart+"upload"+index.MatchEnd)
	}
	// Each step changes something the wrapped lines depend on.
	steps := []func(){
		func() {},
		func() { tr.expanded[3] = true },
		func() { tr.expandAll = true },
		func() { tr.matches, tr.marked = []int{1, 3}, map[int]string{1: marked(1), 3: marked(3)} },
		func() { tr.marked = map[int]string{1: sanitizeText(msgs[1].Text)} },
		func() { tr.matches = nil },
		func() { m.showSource = true },
		func() { m.showSource = false },
		func() { m.lightTheme = true },
		func() { m.noColor = true },
		func() { m.ascii = true },
		func() { tr.expandAll, tr.expanded = false, map[int]bool{} },
		func() { msgs[0].Text = "replaced by a reload" },
		func() { tr.msgs = msgs[5:9] },
		func() { tr.msgs = nil },
	}
	for step, change := range steps {
		change()
		for _, w := range []int{9, 24, 76, 200} {
			for cursor := 0; cursor <= max(0, len(tr.msgs)-1); cursor++ {
				tr.cursor = cursor
				want, wantCursor := m.fullTranscriptLines(tr, w)
				got := m.layoutTranscript(tr, w)
				if got.total() != len(want) || got.cursorLine != wantCursor {
					t.Fatalf("step %d w=%d cursor=%d: %d lines cursor at %d, want %d and %d", step, w, cursor, got.total(), got.cursorLine, len(want), wantCursor)
				}
				for _, h := range []int{1, 7, 1000} {
					for from := 0; from < len(want); from += max(1, len(want)/17) {
						to := min(len(want), from+h)
						if g := got.lines(from, to); !slices.Equal(g, want[from:to]) {
							t.Fatalf("step %d w=%d cursor=%d lines %d-%d:\n%q\nwant\n%q", step, w, cursor, from, to, g, want[from:to])
						}
					}
				}
			}
		}
	}
}

func TestViewportMemoriesListMatchesFullRender(t *testing.T) {
	m := testModel(t)
	catalog := memCatalogFixture()
	for i := range 40 {
		catalog.Entries = append(catalog.Entries, memory.Entry{ID: fmt.Sprint("x", i), Provider: model.ProviderCodex, Category: memory.CategoryNote, Title: awkwardText[:i], ProjectCWD: "/home/dev/repos/atlas", ModTime: testNow})
	}
	m.mem = &memoriesState{open: true, catalog: catalog}
	check := func(name string) {
		n := len(m.mem.visibleEntries())
		if n < 3 {
			t.Fatalf("%s: only %d entries", name, n)
		}
		for sel := -1; sel <= n; sel++ {
			m.mem.sel = sel
			for _, size := range [][2]int{{2, 9}, {30, 0}, {30, 1}, {48, 17}, {90, 6}, {48, 1000}} {
				got, want := m.memList(size[0], size[1]), m.fullMemList(size[0], size[1])
				if got != want {
					t.Fatalf("%s sel=%d size=%v:\n%q\nwant\n%q", name, sel, size, got, want)
				}
			}
		}
	}
	check("list")
	m.mem.searchActive, m.mem.searchQuery = true, "upload"
	for i, e := range catalog.Entries {
		mt := memory.Match{Entry: e, Count: i % 4}
		for j := range i % 4 {
			mt.Snippets = append(mt.Snippets, strings.Repeat("before ", j*9)+"upload "+strings.Repeat("after ", i))
		}
		m.mem.matches = append(m.mem.matches, mt)
	}
	check("search")
}

// transcriptLines is the whole transcript, for tests that look past
// the viewport.
func (m *appModel) transcriptLines(t *transcriptState, w int) ([]string, int) {
	l := m.layoutTranscript(t, w)
	return l.lines(0, l.total()), l.cursorLine
}

// BenchmarkTranscriptKeypress measures J and K in a loaded transcript.
func BenchmarkTranscriptKeypress(b *testing.B) {
	msgs := make([]index.TranscriptMessage, 600)
	for i := range msgs {
		msgs[i] = index.TranscriptMessage{Seq: i + 1, Kind: "message", Role: "user", Text: prose(2000)}
	}
	m := benchModel(b, dataDeps{}, manySessions(1))
	m.transcript = &transcriptState{row: m.sessions[0], msgs: msgs, total: len(msgs), cursor: 300, expanded: map[int]bool{}}
	benchKeys(b, m, "J", "K")
}

// BenchmarkMemoriesKeypress measures j and k in the Memories list.
func BenchmarkMemoriesKeypress(b *testing.B) {
	for _, n := range []int{100, 1000, 5000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			catalog := &memory.Catalog{Sources: []memory.SourceStatus{{Provider: model.ProviderCodex}}}
			for i := range n {
				catalog.Entries = append(catalog.Entries, memory.Entry{ID: strconv.Itoa(i), Provider: model.ProviderCodex, Category: memory.CategoryNote, Title: "Synthetic note " + strconv.Itoa(i), ProjectCWD: "/home/dev/repos/project-" + strconv.Itoa(i%40), Text: prose(500), ModTime: testNow})
			}
			m := benchModel(b, dataDeps{snapshotConfig: func() *config.Config { return &config.Config{} }, loadMemories: (&memLoader{cat: catalog}).load}, manySessions(1))
			_, cmd := m.Update(key("m"))
			m.Update(cmd())
			m.mem.sel = n / 2
			benchKeys(b, m, "j", "k")
		})
	}
}

func (m *appModel) fullTranscriptLines(t *transcriptState, w int) ([]string, int) {
	var lines []string
	cursorLine := 0
	matchSet := map[int]bool{}
	for _, seq := range t.matches {
		matchSet[seq] = true
	}
	for i, msg := range t.msgs {
		if i == t.cursor {
			cursorLine = len(lines)
		}
		marker := "  "
		if i == t.cursor {
			marker = m.styles().accent.Render(m.selectionMarker())
		}
		ts := ""
		if msg.Timestamp != nil {
			ts = " · " + msg.Timestamp.Format("Mon 02 Jan 15:04")
		}
		isTool := msg.Kind != "message"
		expanded := t.expandAll || t.expanded[msg.Seq]
		if isTool && !expanded {
			first := oneLine(firstLine(msg.Text))
			lines = append(lines, marker+m.styles().muted.Render("▸ "+roleLabel(msg)+ts+"  "+truncate(first, w-12)))
			continue
		}
		lines = append(lines, marker+m.styles().accent.Render(roleLabel(msg))+m.styles().muted.Render(ts))
		text := sanitizeText(msg.Text)
		body := markdown.Source(text, w-2)
		if !isTool && !m.showSource {
			body = markdown.Format(text, markdown.Options{Width: w - 2, Prose: proseWidth, Keep: msg.Role == "user" || m.noColor || m.ascii})
		}
		var marks []markdown.Range
		if matchSet[msg.Seq] {
			marks = matchRanges(t.marked[msg.Seq], text)
		}
		for _, l := range body.Lines {
			lines = append(lines, "  "+m.paintLine(l.Mark(marks)))
		}
		lines = append(lines, "", m.rule(w))
	}
	if len(t.msgs) == 0 {
		lines = append(lines, "  Transcript unavailable.")
	}
	return lines, cursorLine
}

func (m *appModel) fullMemList(w, h int) string {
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
	var lines []string
	selectedLine := 0
	for i, e := range entries {
		if i == st.sel {
			selectedLine = len(lines)
		}
		lines = append(lines, m.memCardLines(e, i == st.sel, w)...)
		if st.searchActive && i < len(st.matches) {
			mt := st.matches[i]
			if mt.Count > 0 {
				label := itoa(mt.Count) + " matches"
				if mt.Count == 1 {
					label = "1 match"
				}
				lines = append(lines, "  "+m.styles().muted.Render(truncate(label, max(1, w-2))))
			}
			for _, sn := range mt.Snippets[:min(2, len(mt.Snippets))] {
				query := strings.TrimSpace(st.searchQuery)
				snippet := st.laidOutSnippet(sn, query, max(1, w-2))
				lines = append(lines, "  "+highlightWithStyle(snippet, query, m.styles().match))
			}
		}
		lines = append(lines, "")
	}
	return windowLines(lines, selectedLine, h)
}
