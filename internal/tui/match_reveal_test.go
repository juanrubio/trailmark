package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

// farApart is a message of 122 lines with "zebrafish" on each of the
// named ones, followed by the name.
func farApart(names map[int]string) string {
	lines := make([]string, 122)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d of filler", i)
		if name, ok := names[i]; ok {
			lines[i] = "zebrafish " + name
		}
	}
	return strings.Join(lines, "\n")
}

// revealModel serves msgs in windows of two around a seq, so messages
// far apart are never loaded together, and marks every "zebrafish".
func revealModel(t *testing.T, window int, texts ...string) *appModel {
	t.Helper()
	m := testModel(t)
	var msgs []index.TranscriptMessage
	var matches []int
	for i, text := range texts {
		msgs = append(msgs, index.TranscriptMessage{Seq: i + 1, Role: "user", Kind: "message", Text: text, Line: i + 1})
		if strings.Contains(text, "zebrafish") {
			matches = append(matches, i+1)
		}
	}
	load := func(from int) []index.TranscriptMessage {
		from = max(0, min(from, len(msgs)-window))
		return append([]index.TranscriptMessage(nil), msgs[from:min(len(msgs), from+window)]...)
	}
	m.deps.page = func(context.Context, string, int, int) ([]index.TranscriptMessage, int, error) {
		return load(0), len(msgs), nil
	}
	m.deps.around = func(_ context.Context, _ string, seq, _, _ int) ([]index.TranscriptMessage, int, int, error) {
		w := load(seq - 1)
		return w, w[0].Seq - 1, len(msgs), nil
	}
	m.deps.inSession = func(context.Context, string, string) ([]int, error) { return matches, nil }
	m.deps.marks = func(_ context.Context, _, _ string, from, to int) (map[int]string, error) {
		out := map[int]string{}
		for _, seq := range matches {
			if seq >= from && seq <= to {
				out[seq] = strings.ReplaceAll(msgs[seq-1].Text, "zebrafish", index.MatchStart+"zebrafish"+index.MatchEnd)
			}
		}
		return out, nil
	}
	send(m, "t")
	return m
}

func searchZebrafish(m *appModel) {
	send(m, "/")
	for _, r := range "zebrafish" {
		send(m, string(r))
	}
}

// assertAt checks that the named match is on screen under status.
func assertAt(t *testing.T, m *appModel, name, status string) {
	t.Helper()
	view := ansi.Strip(m.View().Content)
	if name != "" && !strings.Contains(view, "zebrafish "+name) {
		t.Errorf("match %q is off screen:\n%s", name, view)
	}
	if m.transcript.status != status {
		t.Errorf("status = %q, want %q", m.transcript.status, status)
	}
}

func TestSearchScrollsToAMatchFarDownAMessage(t *testing.T) {
	m := revealModel(t, 10, farApart(map[int]string{121: "last"}))
	searchZebrafish(m)
	send(m, "enter")
	assertAt(t, m, "last", "Match 1 of 1")
}

func TestBracketsStepThroughEveryMatch(t *testing.T) {
	m := revealModel(t, 10, farApart(map[int]string{3: "alpha", 60: "bravo", 121: "charlie"}), "nothing here", farApart(map[int]string{90: "delta"}))
	searchZebrafish(m)
	send(m, "enter")
	first := "Match 1 of 2 · 1 of 3 in this message"
	assertAt(t, m, "alpha", first)
	for _, step := range []struct{ key, name, status string }{
		{"]", "bravo", "Match 1 of 2 · 2 of 3 in this message"},
		{"]", "charlie", "Match 1 of 2 · 3 of 3 in this message"},
		{"]", "delta", "Match 2 of 2"},
		{"]", "alpha", first},
		{"[", "delta", "Match 2 of 2"},
		{"[", "charlie", "Match 1 of 2 · 3 of 3 in this message"},
		{"[", "bravo", "Match 1 of 2 · 2 of 3 in this message"},
		{"[", "alpha", first},
	} {
		send(m, step.key)
		assertAt(t, m, step.name, step.status)
	}
}

// Stepping back into a message that is not loaded ends on its last
// match, once its marks arrive.
func TestSteppingBackIntoAnUnloadedMessage(t *testing.T) {
	m := revealModel(t, 2, farApart(map[int]string{3: "alpha", 121: "charlie"}), "filler", "filler", "filler", farApart(map[int]string{50: "delta"}))
	searchZebrafish(m)
	send(m, "enter")
	send(m, "[")
	assertAt(t, m, "delta", "Match 2 of 2")
	send(m, "[")
	assertAt(t, m, "charlie", "Match 1 of 2 · 2 of 2 in this message")
}

func TestOpeningASearchResultShowsTheMatch(t *testing.T) {
	m := revealModel(t, 10, farApart(map[int]string{121: "last"}))
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		row := fixtureSessions()[0]
		hit := index.SearchHit{SourcePath: row.SourcePath, Seq: 1, Kind: "message"}
		return index.ContentResult{Groups: []index.ContentGroup{{Row: row, Count: 1, Hits: []index.SearchHit{hit}}}}, nil
	}
	send(m, "esc")
	send(m, "s")
	for _, r := range "zebrafish" {
		send(m, string(r))
	}
	send(m, "enter")
	send(m, "enter")
	assertAt(t, m, "last", "Match 1 of 1")
}

// Marks arrive after the key that asked for them.
func TestLateMarksDoNotMoveAUserWhoHasScrolled(t *testing.T) {
	for _, k := range []string{"J", "pgdown", "j"} {
		m := revealModel(t, 10, farApart(map[int]string{121: "last"}), "second")
		searchZebrafish(m)
		cmd := press(m, "enter")
		send(m, k)
		before := ansi.Strip(m.View().Content)
		m.Update(cmd())
		if after := ansi.Strip(m.View().Content); after != before {
			t.Errorf("%s then marks: the view moved:\n%s", k, after)
		}
	}
}

func TestWithoutMarksBracketsStepThroughMessages(t *testing.T) {
	for _, fails := range []bool{false, true} {
		m := revealModel(t, 10, farApart(map[int]string{3: "alpha", 121: "charlie"}), farApart(map[int]string{3: "delta"}))
		m.deps.marks = nil
		if fails {
			m.deps.marks = func(context.Context, string, string, int, int) (map[int]string, error) {
				return nil, errors.New("synthetic")
			}
		}
		searchZebrafish(m)
		send(m, "enter")
		send(m, "]")
		if m.transcript.cursor != 1 || m.transcript.lineScroll != 0 || m.transcript.status != "Match 2 of 2" {
			t.Errorf("fails=%v: cursor %d scroll %d status %q", fails, m.transcript.cursor, m.transcript.lineScroll, m.transcript.status)
		}
	}
}

// A resize rewraps the lines, so the offset that showed the match no
// longer does.
func TestTheMatchStaysOnScreenThroughResizeAndHelp(t *testing.T) {
	long := farApart(map[int]string{60: "bravo"})
	long = strings.ReplaceAll(long, "of filler", "of filler that is long enough to wrap when narrow")
	m := revealModel(t, 10, long)
	searchZebrafish(m)
	send(m, "enter")
	for _, size := range [][2]int{{50, 20}, {200, 40}, {60, 14}, {120, 40}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertAt(t, m, "bravo", "Match 1 of 1")
	}
	before := m.View().Content
	send(m, "?")
	send(m, "esc")
	if m.transcript == nil || m.View().Content != before {
		t.Error("help did not return to the same place")
	}
	// Once the user has moved, a resize does not take them back.
	send(m, "K")
	for range 30 {
		send(m, "K")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if strings.Contains(ansi.Strip(m.View().Content), "zebrafish bravo") {
		t.Error("resizing pulled the view back to the match")
	}
}
