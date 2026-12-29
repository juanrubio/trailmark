package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/markdown"
)

// transcriptOf opens a transcript of messages that alternate between
// the user and the agent. A search marks query wherever it occurs.
func transcriptOf(t *testing.T, texts ...string) *appModel {
	t.Helper()
	m := testModel(t)
	var msgs []index.TranscriptMessage
	for i, text := range texts {
		msgs = append(msgs, index.TranscriptMessage{Seq: i + 1, Role: []string{"user", "assistant"}[i%2], Kind: "message", Text: text, Line: i + 1})
	}
	m.deps.around = nil
	m.deps.page = func(context.Context, string, int, int) ([]index.TranscriptMessage, int, error) {
		return msgs, len(msgs), nil
	}
	m.deps.inSession = func(_ context.Context, _, query string) ([]int, error) {
		var seqs []int
		for _, msg := range msgs {
			if strings.Contains(msg.Text, query) {
				seqs = append(seqs, msg.Seq)
			}
		}
		return seqs, nil
	}
	m.deps.marks = func(_ context.Context, _, query string, _, _ int) (map[int]string, error) {
		marked := map[int]string{}
		for _, msg := range msgs {
			marked[msg.Seq] = strings.ReplaceAll(msg.Text, query, index.MatchStart+query+index.MatchEnd)
		}
		return marked, nil
	}
	send(m, "t")
	return m
}

func searchTranscript(m *appModel, query string) {
	m.transcript.query = ""
	send(m, "/")
	typeText(m, query)
	send(m, "enter")
}

// transcriptText is the whole transcript without styles.
func transcriptText(m *appModel, w int) string {
	lines, _ := m.transcriptLines(m.transcript, w)
	return ansi.Strip(strings.Join(lines, "\n"))
}

// highlighted are the texts drawn as a match, in order.
func highlighted(m *appModel, w int) []string {
	lines, _ := m.transcriptLines(m.transcript, w)
	codes := newInk(m.styles().match)
	var out []string
	for _, part := range strings.Split(strings.Join(lines, "\n"), codes.on)[1:] {
		text, _, _ := strings.Cut(part, codes.off)
		out = append(out, text)
	}
	return out
}

func TestTranscriptFormatsRepliesAndKeepsWhatWasTyped(t *testing.T) {
	const text = "Look at **this** and `__init__.py`:\n- one"
	m := transcriptOf(t, text, text)
	got := transcriptText(m, 80)
	for _, want := range []string{"Look at **this** and `__init__.py`:", "- one", "Look at this and __init__.py:", "• one"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	m.noColor = true
	if got := transcriptText(m, 80); strings.Count(got, "**this**") != 2 || strings.Contains(got, "•") {
		t.Errorf("without color the marks stay:\n%s", got)
	}
}

func TestTranscriptProseIsNotTooWide(t *testing.T) {
	m := transcriptOf(t, prose(2000), prose(2000)+"\n\n```\n"+strings.Repeat("x", 150)+"\n```")
	for _, line := range strings.Split(transcriptText(m, 200), "\n") {
		line = strings.TrimRight(line, " ")
		if n := ansi.StringWidth(line); n > proseWidth+2 && !strings.Contains(line, "xxx") && !strings.Contains(line, "───") {
			t.Fatalf("%d cells: %s", n, line)
		}
	}
	if !strings.Contains(transcriptText(m, 200), strings.Repeat("x", 150)) {
		t.Error("code may use the whole width")
	}
}

func TestTranscriptMatchesAreHighlightedInFormattedText(t *testing.T) {
	for _, c := range []struct {
		text, query string
		want        string
	}{
		{"a **foo** bar baz", "foo** bar", "foo| bar"},
		{"see [the docs](https://example.com/guide) now", "example.com", "exam|ple.com"},
		{"see [docs][d]\n\n[d]: https://example.com", "docs", "docs"},
		{"![a cat](cat.png)", "cat", "cat|cat"},
		{"fish &amp; chips", "&amp;", "&"},
		{"5. one\n5. two", "two", "two"},
		{"> quoted\n>\n> ```go\n> func main() {}\n> ```", "func main", "func| main"},
		{"|a|b|\n|-|-|\n|one two three four five six seven|x|", "three four five", "three four|five"},
		{"one\ntwo", "one\ntwo", "one|two"},
	} {
		m := transcriptOf(t, "", c.text)
		searchTranscript(m, c.query)
		got := highlighted(m, 28)
		if strings.Join(got, "|") != c.want {
			t.Errorf("%q in %q: highlighted %q, want %s\n%s", c.query, c.text, got, c.want, transcriptText(m, 28))
		}
		if strings.Contains(transcriptText(m, 28), "Not formatted") {
			t.Errorf("%q in %q is shown as source", c.query, c.text)
		}
	}
}

func TestTranscriptShowsTheSourceForAMatchInTheMarks(t *testing.T) {
	m := transcriptOf(t, "", "a **foo** bar\n\n```\ncode\n```", "", "other **text**")
	for _, query := range []string{"```", "**"} {
		searchTranscript(m, query)
		got := transcriptText(m, 60)
		if !strings.Contains(got, "a **foo** bar") || !strings.Contains(got, "\n  Not formatted: a match is in the marks\n") || len(highlighted(m, 60)) == 0 {
			t.Errorf("%q must be shown and highlighted:\n%s", query, got)
		}
	}
	searchTranscript(m, "foo")
	if got := transcriptText(m, 60); strings.Contains(got, "**foo**") || strings.Contains(got, "Not formatted") {
		t.Errorf("the message must be formatted again:\n%s", got)
	}
}

func TestTranscriptMatchesStandOutWithoutColor(t *testing.T) {
	m := transcriptOf(t, "a **bold** word")
	m.noColor = true
	searchTranscript(m, "word")
	lines, _ := m.transcriptLines(m.transcript, 60)
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "\x1b[1;7mword") {
		t.Errorf("a match must be in reverse video: %q", got)
	}
}

func TestTranscriptSaysWhyAMessageIsNotFormatted(t *testing.T) {
	m := transcriptOf(t, "", "**a** "+strings.Repeat("[a](", 8000), "", "x")
	for _, w := range []int{38, 100} {
		got := transcriptText(m, w)
		if !strings.Contains(got, "Assistant\n  Not formatted: too slow\n  **a**") {
			t.Errorf("no reason at width %d:\n%s", w, got[:200])
		}
		if l := m.layoutTranscript(m.transcript, w); l.total() != strings.Count(got, "\n")+1 {
			t.Errorf("%d lines are drawn, %d counted", strings.Count(got, "\n")+1, l.total())
		}
	}
}

// numbered is a message whose source and formatted text have different
// numbers of lines.
func numbered(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "# marker%03d\n**words** that go on for a while\n```\ncode\n```\n", i)
	}
	return b.String()
}

func topMarker(m *appModel) string {
	view := ansi.Strip(m.View().Content)
	_, after, _ := strings.Cut(view, "marker")
	return (after + "   ")[:3]
}

func TestTranscriptSourceSwitchKeepsThePlace(t *testing.T) {
	m := transcriptOf(t, numbered(0, 60), numbered(100, 160), numbered(200, 260))
	send(m, "j")
	for range 37 {
		send(m, "J")
	}
	before := topMarker(m)
	for i := range 4 {
		send(m, "v")
		if shown := strings.Contains(viewText(m), "**words**"); shown != (i%2 == 0) {
			t.Fatalf("switch %d: source shown %v", i+1, shown)
		}
		if got := topMarker(m); got != before {
			t.Fatalf("after %d switches marker %q is at the top, not %q", i+1, got, before)
		}
	}
}

func TestTranscriptMarksThatArriveLateKeepThePlace(t *testing.T) {
	m := transcriptOf(t, numbered(0, 60), numbered(100, 160))
	m.transcript.query = "**"
	send(m, "/")
	marks := press(m, "enter")
	if marks == nil {
		t.Fatal("precondition: matches must be marked")
	}
	send(m, "j")
	for range 40 {
		send(m, "J")
	}
	before := topMarker(m)
	m.Update(marks())
	if !strings.Contains(viewText(m), "**words**") {
		t.Fatal("precondition: the marks must turn the message into its source")
	}
	if got := topMarker(m); got != before {
		t.Errorf("marker %q is at the top, not %q", got, before)
	}
}

func TestMatchRanges(t *testing.T) {
	mark := strings.NewReplacer("<", index.MatchStart, ">", index.MatchEnd)
	for _, c := range []struct {
		marked, text string
		want         []markdown.Range
	}{
		{"", "abc", nil},
		{"<ab>c<d>", "abcd", []markdown.Range{{Start: 0, End: 2}, {Start: 3, End: 4}}},
		{"é<é>", "éé", []markdown.Range{{Start: 2, End: 4}}},
		{"<ab", "ab", []markdown.Range{{Start: 0, End: 2}}},
		{"<ab>", "other", nil}, // the text has changed since
	} {
		if got := matchRanges(mark.Replace(c.marked), c.text); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%q: %v, want %v", c.marked, got, c.want)
		}
	}
}

func TestTranscriptHintsFitEightyColumns(t *testing.T) {
	m := transcriptOf(t, "", "text")
	m.width, m.height = 80, 24
	for range 2 {
		view := viewText(m)
		for _, hint := range []string{"/ Search", "v " + switchLabel(m.showSource), "c Copy", "Esc Back"} {
			if !strings.Contains(view, hint) {
				t.Errorf("missing %q:\n%s", hint, view)
			}
		}
		send(m, "v")
	}
}
