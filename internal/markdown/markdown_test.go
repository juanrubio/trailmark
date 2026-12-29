package markdown

import (
	"strings"
	"testing"
)

// show is the text of a layout, one row per line, without the spaces
// that fill a row of code.
func show(l *Layout) string {
	var rows []string
	for _, line := range l.Lines {
		rows = append(rows, strings.TrimRight(line.Text(), " "))
	}
	return strings.Join(rows, "\n")
}

func lines(s ...string) string { return strings.Join(s, "\n") }

func TestMarksHidden(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"heading", "# Title\ntext", lines("Title", "", "text")},
		{"underlined heading", "Title\n=====\ntext", lines("Title", "", "text")},
		{"heading after text", "text\n## Next ##\nmore", lines("text", "", "Next", "", "more")},
		{"emphasis", "a **b** *c* ~~d~~ ***e***", "a b c d e"},
		{"inline code", "run `go test ./...` now", "run go test ./... now"},
		{"code with backticks", "``a ` b``", "a ` b"},
		{"link", "see [docs](https://example.com/a) now", "see docs (https://example.com/a) now"},
		{"link with a title", `[docs](https://example.com "The docs")`, `docs (https://example.com "The docs")`},
		{"link that is its address", "[https://example.com](https://example.com)", "https://example.com"},
		{"address that is almost the text", "[a](A)", "a (A)"},
		{"automatic links", "<https://example.com> and https://example.org.", "https://example.com and https://example.org."},
		{"reference link", "[docs][d] and [d]\n\n[d]: https://example.com", lines("docs [d] and d", "", "[d]: https://example.com")},
		{"image", "![a cat](cat.png)", "[image: a cat] (cat.png)"},
		{"bullets", "- a\n- b\n  - c\n* d", lines("• a", "• b", "  • c", "• d")},
		{"loose list", "- a\n\n- b", lines("• a", "", "• b")},
		{"numbers", "9. a\n10. b", lines(" 9. a", "10. b")},
		{"numbers as shown elsewhere", "1. a\n1. b\n1. c", lines("1. a", "2. b", "3. c")},
		{"tasks", "- [ ] a\n- [x] b", lines("[ ] a", "[x] b")},
		{"task with a tab", "- [\t] a", "[ ] a"},
		{"quote", "> a\n> b\n\nc", lines("│ a", "│ b", "", "c")},
		{"nested quote", "> a\n>> b", lines("│ a", "│ │ b")},
		{"rule", "a\n\n---\n\nb", lines("a", "", "──────────", "", "b")},
		{"code block", "a\n\n```go\nfunc a() {\n\tb()\n}\n```\nc", lines("a", "", "  go", "  func a() {", "      b()", "  }", "c")},
		{"indented code", "a\n\n    b\n      c", lines("a", "", "  b", "    c")},
		{"table", "| a | bbb |\n|---|---:|\n| cc | d |", lines("a  │ bbb", "───┼────", "cc │   d")},
		{"escapes", `\*a\* 1\. C:\dir`, `*a* 1. C:\dir`},
		{"references", "a &amp; b &lt;c&gt; &copy; &nosuch; &#65;", "a & b <c> © &nosuch; A"},
		{"unsafe references stay", "&#27;[31m &#x9b; &#8206;a &#0;", "&#27;[31m &#x9b; &#8206;a &#0;"},
		{"html", "a <b>c</b>\n\n<div>\nx\n</div>", lines("a <b>c</b>", "", "<div>", "x", "</div>")},
		{"hard break", "a  \nb\\\nc", lines("a", "b", "c")},
		{"lines are kept", "a\nb", lines("a", "b")},
		{"empty", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := Format(c.src, Options{Width: 80})
			if got := show(l); got != c.want || l.Reason != Formatted {
				t.Errorf("reason %d, got:\n%s\nwant:\n%s", l.Reason, got, c.want)
			}
		})
	}
}

func TestMarksKept(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"inline", "a **b** `c` [d](e) &amp; \\*", "a **b** `c` [d](e) &amp; \\*"},
		{"heading", "a\n# b\nc", lines("a", "", "# b", "", "c")},
		{"list", "- a\n  - b", lines("- a", "  - b")},
		{"numbers", "1. a\n1. b", lines("1. a", "1. b")},
		{"table", "|a|bbb|\n|---|:-:|\n|cccc|d|", lines("| a    | bbb |", "| ---  | :-: |", "| cccc | d   |")},
		{"table without outer pipes", "a|bbb\n-|-\ncccc|d", lines("a    | bbb", "-    | -", "cccc | d")},
		{"code", "```go\na\n```", lines("  ```go", "  a", "  ```")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := show(Format(c.src, Options{Width: 80, Keep: true})); got != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

// spanStyle is the style of the first span that contains text.
func spanStyle(t *testing.T, l *Layout, text string) Style {
	t.Helper()
	for _, line := range l.Lines {
		for _, s := range line.Spans {
			if strings.Contains(s.Text, text) {
				return s.Style
			}
		}
	}
	t.Fatalf("%q is not shown in one span:\n%s", text, show(l))
	return 0
}

func TestStyles(t *testing.T) {
	src := "# one\n\n### three\n\n**bold *both*** ~~gone~~ `code` [link](https://example.com)\n\n> quote\n\n```sh\nls\n```\n"
	for _, keep := range []bool{false, true} {
		l := Format(src, Options{Width: 80, Keep: keep})
		for text, want := range map[string]Style{
			"one": Bold | Accent, "three": Bold, "bold": Bold, "both": Bold | Italic,
			"gone": Strike, "code": Code, "link": Link, "quote": 0, "sh": Block | Muted, "ls": Block,
		} {
			if got := spanStyle(t, l, text); got != want {
				t.Errorf("keep %v: style of %q is %b, want %b", keep, text, got, want)
			}
		}
	}
	hidden := Format(src, Options{Width: 80})
	if got := spanStyle(t, hidden, "(https://example.com)"); got != Muted {
		t.Errorf("address has style %b", got)
	}
}

func TestLinksThatMayBeOpened(t *testing.T) {
	for src, want := range map[string]string{
		"[a](https://example.com/x)": "https://example.com/x",
		"[a](HTTP://example.com)":    "HTTP://example.com",
		"[a](file:///etc/passwd)":    "",
		"[a](javascript:alert)":      "",
		"[a](docs/a.md)":             "",
		"<https://example.com>":      "https://example.com",
		"www.example.com":            "http://www.example.com",
		"[a](https://example.com/é)": "https://example.com/%C3%A9",
	} {
		l := Format(src, Options{Width: 80})
		if got := l.Lines[0].Spans[0].URL; got != want {
			t.Errorf("%s opens %q, want %q", src, got, want)
		}
		if got := Format(src, Options{Width: 80, Keep: true}).Lines[0].Spans[0].URL; got != want {
			t.Errorf("%s with its marks opens %q, want %q", src, got, want)
		}
	}
}

func TestWrapping(t *testing.T) {
	for _, c := range []struct {
		name, src string
		o         Options
		want      string
	}{
		{"list items hang", "- one two three four five", Options{Width: 20}, lines("• one two three four", "  five")},
		{"marks kept", "- one two three four five", Options{Width: 20, Keep: true}, lines("- one two three four", "  five")},
		{"quote bar on every row", "> one two three four five", Options{Width: 20}, lines("│ one two three four", "│ five")},
		{"long word", strings.Repeat("a", 25), Options{Width: 10}, lines("aaaaaaaaaa", "aaaaaaaaaa", "aaaaa")},
		{"spaces up to the edge", "```\nabc     " + strings.Repeat("d", 12) + "\n```", Options{Width: 10}, lines("  abc", "  dddddddd", "  dddd")},
		{"after a hyphen", "one-two-three", Options{Width: 8}, lines("one-two-", "three")},
		{"not before an option", "run it -v", Options{Width: 8}, lines("run it", "-v")},
		{"wide characters", "日本語日本語", Options{Width: 5}, lines("日本", "語日", "本語")},
		{"code", "```\n  a = b(c, d)\n  abcdefgh\n```", Options{Width: 10}, lines("    a =", "  b(c, d)", "    abcdef", "  gh")},
		{"tabs wider than a row", "```\n\t\t\ta\n```", Options{Width: 8}, lines("  a")},
		{"prose is narrower than code", "one two three\n\n```\none two three\n```", Options{Width: 20, Prose: 8}, lines("one two", "three", "", "  one two three")},
		{"joined", "one\ntwo\n\nthree", Options{Width: 20, Join: true}, lines("one two", "", "three")},
		{"joined with marks", "one\ntwo\n\nthree", Options{Width: 20, Join: true, Keep: true}, lines("one two", "", "three")},
		{"cells wrap", "|a|b|\n|-|-|\n|one two three|four five six|", Options{Width: 21}, lines("a         │ b", "──────────┼──────────", "one two   │ four five", "three     │ six")},
		{"too narrow for a table", "|aaaaaaaaa|bbbbbbbbb|\n|-|-|\n|c|d|", Options{Width: 15}, lines("|aaaaaaaaa|bbbb", "bbbbb|", "|-|-|", "|c|d|")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := show(Format(c.src, c.o)); got != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestATableKeepsCellsTheHeaderHasNoColumnFor(t *testing.T) {
	l := Format("|a|b|\n|-|-|\n|c|d|extra|", Options{Width: 80})
	if !strings.Contains(show(l), "extra") {
		t.Errorf("a cell is missing:\n%s", show(l))
	}
}

func TestSourceIsShownAsWritten(t *testing.T) {
	l := Source("# a\n  - **b**\n\tc\n", 20)
	if want := lines("# a", "  - **b**", "    c"); show(l) != want || l.Reason != AsSource {
		t.Errorf("reason %d, got:\n%s", l.Reason, show(l))
	}
}

func TestPositions(t *testing.T) {
	src := "# Title\n\none **two** three\n\n- item\n"
	l := Format(src, Options{Width: 80})
	for i, line := range l.Lines {
		if line.Text() == "" {
			continue
		}
		at := l.OffsetAt(i)
		if l.RowAt(at) != i {
			t.Errorf("row %d starts at %d, which is on row %d", i, at, l.RowAt(at))
		}
	}
	source := Source(src, 80)
	if row := source.RowAt(l.OffsetAt(2)); row != 2 {
		t.Errorf("the third row is on row %d of the source", row)
	}
	if got := l.OffsetAt(len(l.Lines)); got != len(src) {
		t.Errorf("after the last row: %d, want %d", got, len(src))
	}
}

func TestShows(t *testing.T) {
	src := "a [docs](https://example.com) **b** &amp; <https://example.com>\n\n```go\nx\n```"
	l := Format(src, Options{Width: 80})
	at := func(s string) Range {
		i := strings.Index(src, s)
		return Range{i, i + len(s)}
	}
	for s, want := range map[string]bool{
		"docs": true, "example": true, "**b**": true, "**": false, "&amp;": true, "```": false, "go": true, "docs](https": true,
	} {
		if got := l.Shows(at(s)); got != want {
			t.Errorf("Shows(%q) = %v", s, got)
		}
	}
	same := "[Docs](Docs)"
	if l := Format(same, Options{Width: 80}); l.Shows(Range{7, 11}) {
		t.Error("an address that is left out counts as shown")
	}
}

func TestMark(t *testing.T) {
	src := "one **two** &amp; three"
	l := Format(src, Options{Width: 80})
	line := l.Lines[0].Mark([]Range{{2, 8}, {14, 15}, {len(src) - 2, len(src)}})
	var got []string
	for _, s := range line.Spans {
		if s.Style&Match != 0 {
			got = append(got, s.Text)
		}
	}
	if strings.Join(got, "|") != "e |tw|&|ee" {
		t.Errorf("marked %q", got)
	}
	if line.Text() != l.Lines[0].Text() || l.Lines[0].Mark(nil).Text() != line.Text() {
		t.Errorf("text changed to %q", line.Text())
	}
}

func TestSyntaxColors(t *testing.T) {
	src := "> ```go\n> func a() string { return \"x\" } // done\n> ```\n"
	colored := func(l *Layout) map[Style]string {
		got := map[Style]string{}
		for i, line := range l.Lines {
			if line.Code == 0 {
				continue
			}
			row := l.Row(i)
			if row.Text() != line.Text() {
				t.Errorf("colors changed %q to %q", line.Text(), row.Text())
			}
			for _, s := range row.Spans {
				if style := s.Style &^ Block; style != 0 {
					got[style] += s.Text + ";"
				}
			}
		}
		return got
	}
	for _, keep := range []bool{false, true} {
		got := colored(Format(src, Options{Width: 80, Keep: keep}))
		if got[Accent] != "func;string;return;" || got[Link] != `"x";` || !strings.HasSuffix(got[Muted], "// done;") {
			t.Errorf("keep %v: %v", keep, got)
		}
	}
	for name, src := range map[string]string{
		"unknown language": "```nosuch\nfunc\n```",
		"no language":      "```\nfunc\n```",
		"large block":      "```go\n" + strings.Repeat("func a() {}\n", 2000) + "```",
	} {
		if got := colored(Format(src, Options{Width: 80})); len(got) != 0 {
			t.Errorf("%s has colors", name)
		}
	}
}
