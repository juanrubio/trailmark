package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

const markedPassage = "redeploy the " + index.MatchStart + "deployment" + index.MatchEnd +
	" and " + index.MatchStart + "deploy the pipeline" + index.MatchEnd + " now"

var plainPassage = strings.NewReplacer(index.MatchStart, "", index.MatchEnd, "").Replace(markedPassage)

func markedModel(t *testing.T) *appModel {
	t.Helper()
	m := testModel(t)
	msgs := []index.TranscriptMessage{{Seq: 1, Role: "user", Kind: "message", Text: plainPassage, Line: 1}}
	m.deps.around = nil
	m.deps.page = func(context.Context, string, int, int) ([]index.TranscriptMessage, int, error) {
		return msgs, 1, nil
	}
	m.deps.inSession = func(context.Context, string, string) ([]int, error) { return []int{1}, nil }
	m.deps.marks = func(context.Context, string, string, int, int) (map[int]string, error) {
		return map[int]string{1: markedPassage}, nil
	}
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		row := fixtureSessions()[0]
		hit := index.SearchHit{SourcePath: row.SourcePath, Seq: 1, Kind: "message", Snippet: markedPassage}
		return index.ContentResult{Groups: []index.ContentGroup{{Row: row, Count: 1, Hits: []index.SearchHit{hit}}}}, nil
	}
	return m
}

// assertMarked checks that exactly the marked words are styled, at a
// width that wraps the matched phrase over several lines.
func assertMarked(t *testing.T, m *appModel) {
	t.Helper()
	lines, _ := m.transcriptLines(m.transcript, 16)
	got := strings.Join(lines, "\n")
	for _, word := range []string{"deployment", "deploy", "pipeline"} {
		if !strings.Contains(got, m.styles().match.Render(word)) && !strings.Contains(got, m.styles().match.Render("deploy the")) {
			t.Errorf("%q not highlighted:\n%q", word, got)
		}
	}
	for _, word := range []string{"redeploy", "now", "and"} {
		if !strings.Contains(got, word) {
			t.Errorf("%q split by highlighting:\n%q", word, got)
		}
	}
	if strings.ContainsAny(got, index.MatchStart+index.MatchEnd) {
		t.Errorf("markers rendered:\n%q", got)
	}
}

func TestPassageOpenedFromSearchIsHighlighted(t *testing.T) {
	m := markedModel(t)
	send(m, "s")
	for _, r := range "zzz" {
		send(m, string(r))
	}
	send(m, "enter")
	view := m.View().Content
	// The frame repaints the background after each style reset.
	styled := strings.TrimSuffix(m.styles().match.Render("deployment"), "\x1b[m")
	if !strings.Contains(view, styled) || !strings.Contains(ansi.Strip(view), "redeploy the [deployment] and [deploy the pipeline] now") {
		t.Errorf("result snippet does not mark what matched:\n%q", view)
	}
	send(m, "enter")
	if m.transcript == nil || len(m.transcript.matches) != 1 {
		t.Fatal("opened passage has no match navigation")
	}
	assertMarked(t, m)
}

func TestTranscriptSearchHighlightsWhatMatched(t *testing.T) {
	m := markedModel(t)
	send(m, "t")
	send(m, "/")
	for _, r := range "deploy" {
		send(m, string(r))
	}
	send(m, "enter")
	assertMarked(t, m)
}

func TestMarkLinesFollowsWrapping(t *testing.T) {
	style := testModel(t).styles().match
	on := style.Render
	lines := markLines(wrapTranscript("alpha beta\tgamma delta", 11), "alpha "+index.MatchStart+"beta\tgamma"+index.MatchEnd+" delta", style)
	got := strings.Join(lines, "|")
	if want := "alpha " + on("beta") + "|" + on("gamma") + " delta"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// Marking tokenizes every loaded message, so drawing and key
// handling must not wait for it.
func TestMarkingRunsOutsideTheUpdateLoop(t *testing.T) {
	m := markedModel(t)
	calls := 0
	marks := m.deps.marks
	m.deps.marks = func(ctx context.Context, path, query string, from, to int) (map[int]string, error) {
		calls++
		return marks(ctx, path, query, from, to)
	}
	send(m, "t")
	send(m, "/")
	for _, r := range "deploy" {
		send(m, string(r))
	}
	cmd := press(m, "enter")
	m.View()
	if calls != 0 || cmd == nil {
		t.Fatalf("marked while handling the key: %d calls, cmd %v", calls, cmd != nil)
	}
	m.Update(cmd())
	send(m, "j")
	m.View()
	if calls != 1 {
		t.Errorf("a loaded window is marked once, got %d", calls)
	}
}

// Seq 0 is a window like any other: it is asked for once.
func TestAMessageWithSeqZeroIsMarkedOnce(t *testing.T) {
	m := markedModel(t)
	m.deps.page = func(context.Context, string, int, int) ([]index.TranscriptMessage, int, error) {
		return []index.TranscriptMessage{{Seq: 0, Role: "user", Kind: "message", Text: plainPassage, Line: 1}}, 1, nil
	}
	m.deps.inSession = func(context.Context, string, string) ([]int, error) { return []int{0}, nil }
	send(m, "t")
	send(m, "/")
	send(m, "d")
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("no marks asked for")
	}
	if _, again := m.Update(cmd()); again != nil {
		t.Error("the delivered window was asked for again")
	}
}
