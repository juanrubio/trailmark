package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

// overviewOf shows the overview of a session with these texts.
func overviewOf(t *testing.T, initial, user, reply string) *appModel {
	t.Helper()
	m := testModel(t)
	m.deps.overview = func(context.Context, string) (*index.Overview, error) {
		return &index.Overview{InitialRequest: initial, LatestUser: user, LatestAssistant: reply}, nil
	}
	m.width, m.height = 80, 40
	m.detail, m.detailFor = nil, ""
	m.refreshDetail()
	m.overviewOpen, m.focus = true, focusOverview
	return m
}

func findInOverview(m *appModel, query string) {
	m.overviewFind.query = ""
	send(m, "/")
	typeText(m, query)
	send(m, "enter")
}

func TestOverviewFormatsTheReplyAndKeepsWhatWasTyped(t *testing.T) {
	m := overviewOf(t, "Fix **this**", "and `that`", "# Done\n\nAll **good**:\n\n- one\n- two")
	view := viewText(m)
	for _, want := range []string{"Fix **this**", "and `that`", "Done", "All good:", "• one"} {
		if !strings.Contains(view, want) {
			t.Errorf("missing %q:\n%s", want, view)
		}
	}
	lines := strings.Split(view, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	if text := strings.Join(lines, "\n"); !strings.Contains(text, "\nUser\nand `that`\n\nAgent reported\nDone\n") {
		t.Errorf("each label must be on a line of its own:\n%s", view)
	}
	m.noColor = true
	if view := viewText(m); !strings.Contains(view, "All **good**:") || !strings.Contains(view, "- one") {
		t.Errorf("without color the marks stay:\n%s", view)
	}
}

func TestOverviewFindSeesTheTextAsDisplayed(t *testing.T) {
	reply := "All **good** here: [docs](https://example.com)\n\n" +
		"- a phrase that is long enough to wrap onto the next line, where **it goes** on\n\n" +
		"|name|value|\n|-|-|\n|first|1|\n|second|2|\n\n```go\nfunc main() {}\n```"
	for query, want := range map[string]int{
		"all good here":          1,
		"docs (https://example":  1,
		"**good**":               0,
		"next line, where it":    1,
		"onto the next line, wh": 1,
		"first":                  1,
		"value first":            0, // not next to each other
		"func main":              1,
		"•":                      0,
	} {
		m := overviewOf(t, "", "", reply)
		findInOverview(m, query)
		if got := len(m.overviewFind.matches); got != want {
			t.Errorf("%q: %d matches, want %d\n%s", query, got, want, viewText(m))
		}
	}
	m := overviewOf(t, "", "", reply)
	send(m, "v")
	findInOverview(m, "**good**")
	if got := len(m.overviewFind.matches); got != 1 {
		t.Errorf("the source has markup to find: %d matches", got)
	}
}

func TestOverviewFindHighlightsAcrossStylesAndRows(t *testing.T) {
	m := overviewOf(t, "", "", "Some **bold** text and a [link](https://example.com/a).\n\n> a quoted phrase that is long enough to wrap onto the next row of the pane, here")
	for query, want := range map[string]string{
		"some bold text": "Some bold text",
		"link (https":    "link (https",
		"the pane, here": "the pane, here",
		"quoted phrase":  "quoted phrase",
	} {
		findInOverview(m, query)
		found := m.overviewFind.matches
		if len(found) != 1 {
			t.Fatalf("%q: %d matches", query, len(found))
		}
		lines := strings.Split(ansi.Strip(m.renderOverview(76, 400)), "\n")
		var got []string
		for _, part := range found[0].parts {
			got = append(got, string([]rune(lines[part.line-m.overviewScroll])[part.start:part.end]))
		}
		if text := strings.Join(got, " "); strings.Join(strings.Fields(text), " ") != want {
			t.Errorf("%q marks %q", query, got)
		}
	}
	// The highlight is one piece, spaces included, with and without color.
	for _, m.noColor = range []bool{false, true} {
		findInOverview(m, "quoted phrase")
		match := newInk(m.styles().match.Underline(true))
		if got := m.renderOverview(76, 400); !strings.Contains(got, match.on+"quoted phrase"+match.off) {
			t.Errorf("no color %v: not highlighted: %q", m.noColor, got)
		}
	}
}

func TestOverviewSourceSwitchKeepsThePlace(t *testing.T) {
	m := overviewOf(t, "short", "short", numbered(0, 60))
	send(m, "v") // both views start at the top
	send(m, "v")
	if m.overviewScroll != 0 {
		t.Fatalf("scrolled to %d", m.overviewScroll)
	}
	for range 60 {
		send(m, "j")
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

func TestSourceSwitchIsSharedWithTheTranscript(t *testing.T) {
	m := transcriptOf(t, "", "some **bold** text")
	send(m, "v")
	if !strings.Contains(viewText(m), "**bold**") {
		t.Fatal("v must show the source")
	}
	send(m, "esc")
	if !m.showSource {
		t.Error("the overview must show the source too")
	}
	send(m, "enter")
	if view := viewText(m); !strings.Contains(view, "v Formatted") {
		t.Errorf("the hint must name the other view:\n%s", view)
	}
}

func TestSourceSwitchInTheList(t *testing.T) {
	m := overviewOf(t, "", "", "All **good**")
	m.overviewOpen, m.focus = false, focusList
	send(m, "v")
	if m.showSource {
		t.Error("nothing to switch in a narrow list")
	}
	m.width = 140
	send(m, "v")
	if !m.showSource || !strings.Contains(viewText(m), "All **good**") {
		t.Errorf("a wide list shows the overview beside it:\n%s", viewText(m))
	}
}

func TestOverviewSaysWhyATextIsNotFormatted(t *testing.T) {
	slow := "**a** " + strings.Repeat("[a](", 8000)
	m := overviewOf(t, slow, "", slow)
	send(m, "g")
	for _, w := range []int{38, 100} {
		view := regexp.MustCompile(` *\n`).ReplaceAllString(ansi.Strip(m.renderOverview(w, 4000)), "\n")
		for _, want := range []string{"Initial request\nNot formatted: too slow\n**a**", "Agent reported\nNot formatted: too slow\n**a**"} {
			if !strings.Contains(view, want) {
				t.Errorf("missing %q at width %d", want, w)
			}
		}
	}
}

// A character can be more than one code point: an accent that follows its
// letter, or an emoji made of several.
func TestFindMarksWholeCharacters(t *testing.T) {
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467"
	for _, c := range []struct{ text, query, want string }{
		{"a cafe\u0301 here", "cafe", "cafe\u0301"},
		{"a cafe\u0301 here", "\u0301 h", "e\u0301 h"},
		{"x " + family + " y", "\U0001F469", family},
		{"x " + family + " y", family, family},
		{"plain words", "in w", "in w"},
	} {
		m := overviewOf(t, "", "", c.text)
		m.overviewFind.query = c.query
		lines := []string{c.text}
		m.overviewFind.matches = findOverviewMatches(lines, nil, c.query)
		m.highlightOverviewMatches(lines, 0, 1)
		codes := newInk(m.styles().match.Underline(true))
		if _, rest, ok := strings.Cut(lines[0], codes.on); !ok || !strings.HasPrefix(rest, c.want+codes.off) {
			t.Errorf("%q in %q: %q", c.query, c.text, lines[0])
		}
		if got := ansi.Strip(lines[0]); got != c.text {
			t.Errorf("the text became %q", got)
		}
	}
}
