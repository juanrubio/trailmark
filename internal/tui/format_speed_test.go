package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/memory"
)

// markdownText is n bytes of synthetic Markdown of every kind.
func markdownText(n int) string {
	const part = "## Upload worker\n\nThe **synthetic** worker retries each `upload` and records the [result](https://example.com/result).\n\n" +
		"- first *point* about the queue\n- second point, with a longer explanation of what was changed and why it matters\n  1. nested\n\n" +
		"| File | Change |\n|---|---:|\n| `worker.go` | Retry with a bounded backoff |\n| `queue.go` | 12 |\n\n" +
		"```go\nfunc retry(n int) error { // bounded\n\treturn fmt.Errorf(\"attempt %d\", n)\n}\n```\n\n> Keep the key when retrying.\n\n"
	return strings.Repeat(part, n/len(part)+1)[:n]
}

func markdownTranscript(m *appModel, messages, size int) *transcriptState {
	msgs := make([]index.TranscriptMessage, messages)
	for i := range msgs {
		msgs[i] = index.TranscriptMessage{Seq: i + 1, Kind: "message", Role: []string{"user", "assistant"}[i%2], Text: markdownText(size)}
	}
	return &transcriptState{row: m.sessions[0], msgs: msgs, total: len(msgs), expanded: map[int]bool{}}
}

// BenchmarkTranscriptFirstFrame measures formatting 200 messages and
// drawing the first screen of them.
func BenchmarkTranscriptFirstFrame(b *testing.B) {
	for _, size := range []int{1000, 5000} {
		b.Run(fmt.Sprintf("%dKB", size*200/1000), func(b *testing.B) {
			m := benchModel(b, dataDeps{}, manySessions(1))
			for b.Loop() {
				m.transcript = markdownTranscript(m, 200, size)
				m.View()
			}
		})
	}
}

// BenchmarkOverviewSelection measures moving to another session whose
// overview has long texts.
func BenchmarkOverviewSelection(b *testing.B) {
	calls := 0
	deps := dataDeps{overview: func(context.Context, string) (*index.Overview, error) {
		calls++ // never the same text twice
		return &index.Overview{InitialRequest: itoa(calls) + markdownText(20_000), LatestUser: itoa(calls) + markdownText(20_000), LatestAssistant: itoa(calls) + markdownText(20_000)}, nil
	}}
	m := benchModel(b, deps, manySessions(100))
	m.width = 160
	benchKeys(b, m, "j", "k")
}

// Nothing may be wider than its pane before the pane cuts it off.
func TestFormattedTextFitsEveryWidthThemeAndMode(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	text := markdownText(2000) + "\n" + awkwardText + "\n\n|" + strings.Repeat("column|", 12) + "\n|" + strings.Repeat("-|", 12) + "\n|a\tb|\tc|\n"
	note := memory.Entry{ID: "wide", Text: text, RawText: text}
	tr := &transcriptState{row: m.sessions[0], total: 2, expanded: map[int]bool{}, msgs: []index.TranscriptMessage{
		{Seq: 1, Kind: "message", Role: "user", Text: text}, {Seq: 2, Kind: "message", Role: "assistant", Text: text}}}
	check := func(what string, w int, lines []string) {
		t.Helper()
		for _, line := range lines {
			if n := lipgloss.Width(line); n > w {
				t.Fatalf("%s, theme %s, light %v, no color %v, ascii %v: %d cells in %d: %q", what, m.themeName, m.lightTheme, m.noColor, m.ascii, n, w, ansi.Strip(line))
			}
		}
	}
	for w := 24; w <= 240; w += 7 {
		for i, theme := range []string{"green", "monokai", "blue", "amber", "green", "green"} {
			m.themeName, m.lightTheme, m.noColor, m.ascii = theme, w%2 == 0, i == 4, i == 5
			lines, _ := m.transcriptLines(tr, w)
			check("transcript", w, lines)
			check("memory", w, noteLines(m, note, w))
		}
	}
}
