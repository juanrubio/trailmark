package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

// hostile holds terminated sequences: an early end of bracketed
// paste, an OSC title and a bare control byte, plus whitespace that
// must survive.
const hostile = "before\x1b[201~rm -rf x\n\tindented\x1b]0;title\x07 after\x08"

const hostileCleaned = "beforerm -rf x\n\tindented after"

// assertCopiedAsPreviewed confirms the open preview and checks that
// the clipboard got the sanitized string the preview holds.
func assertCopiedAsPreviewed(t *testing.T, m *appModel) {
	t.Helper()
	if m.overlay != overlayCopyPreview {
		t.Fatal("no copy preview")
	}
	shown := m.copyPreview.text
	send(m, "enter")
	got := m.deps.copier.(*fakeClipboard).text
	if got != shown {
		t.Errorf("copied %q, previewed %q", got, shown)
	}
	if !strings.Contains(got, hostileCleaned) || strings.ContainsAny(got, "\x1b\x07\x08") {
		t.Errorf("copied text not sanitized: %q", got)
	}
}

func TestSessionContextIsCopiedSanitized(t *testing.T) {
	for _, moves := range []int{1, 2} { // initial request, latest exchange
		m := testModel(t)
		m.deps.overview = func(context.Context, string) (*index.Overview, error) {
			ex := index.Excerpt{Text: hostile, Line: 1}
			return &index.Overview{Initial: ex, LatestUserEx: ex, LatestAsstEx: ex}, nil
		}
		m.detailFor = ""
		send(m, "c")
		for range moves {
			send(m, "j")
		}
		send(m, "enter")
		assertCopiedAsPreviewed(t, m)
	}
}

func TestTranscriptMessageIsCopiedSanitized(t *testing.T) {
	m := testModel(t)
	m.deps.around = nil
	m.deps.page = func(context.Context, string, int, int) ([]index.TranscriptMessage, int, error) {
		return []index.TranscriptMessage{{Seq: 1, Role: "user", Kind: "message", Text: hostile, Line: 1}}, 1, nil
	}
	send(m, "t")
	send(m, "c")
	assertCopiedAsPreviewed(t, m)
}

func TestMemoryIsCopiedSanitized(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note")
	for i := range m.mem.catalog.Entries {
		m.mem.catalog.Entries[i].Text = hostile
	}
	send(m, "c")
	got := m.deps.copier.(*fakeClipboard).text
	if !strings.HasPrefix(got, hostileCleaned+"\n\nSource: ") || strings.ContainsAny(got, "\x1b\x07\x08") {
		t.Errorf("copied %q", got)
	}
}

// A path is never rewritten: it would name another directory.
func TestDirectoryWithControlCharactersIsNotCopied(t *testing.T) {
	for _, dir := range []string{"/work/a\x1b[201~b", "/work/two\nlines", "/work/tab\there", "/work/gpj.\u202eexe", "/work/c1\u009bm"} {
		m := testModel(t)
		rows := fixtureSessions()[:1]
		rows[0].CWD = dir
		m.sessions = rows
		m.detailFor = ""
		send(m, "c")
		view := m.View().Content
		if !strings.Contains(view, "control or bidirectional") {
			t.Errorf("%q: menu does not say why:\n%s", dir, view)
		}
		send(m, "enter")
		if m.overlay != overlayCopyMenu || m.deps.copier.(*fakeClipboard).text != "" {
			t.Errorf("%q: offered for copying", dir)
		}
	}
	m := testModel(t)
	send(m, "c")
	send(m, "enter")
	send(m, "enter")
	if got := m.deps.copier.(*fakeClipboard).text; got != "/home/dev/repos/trailmark" {
		t.Errorf("ordinary directory copied as %q", got)
	}
}
