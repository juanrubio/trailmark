package markdown

import (
	"strconv"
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
		{"numbers from a hundred", "100. a\n7. b", lines("100. a", "  7. b")},
		{"tabs around cells", "|\ta\t|b|\n|-|-|\n|c|\td|", lines("a │ b", "──┼──", "c │ d")},
		{"numbers of one digit", "8. a\n9. b", lines("8. a", "9. b")},
		{"numbers as written", "2. a\n5. b\n9. c", lines("2. a", "5. b", "9. c")},
		{"numbers with zeros", "01) a\n02) b", lines("01) a", "02) b")},
		{"one number again", "7. a\n\ntext\n\n7. b", lines("7. a", "", "text", "", "7. b")},
		{"the same number for all", "1. a\n1. b\n1. c", lines("1. a", "2. b", "3. c")},
		{"tasks", "- [ ] a\n- [x] b", lines("[ ] a", "[x] b")},
		{"task with a tab", "- [\t] a", "[ ] a"},
		{"quote", "> a\n> b\n\nc", lines("│ a", "│ b", "", "c")},
		{"nested quote", "> a\n>> b", lines("│ a", "│ │ b")},
		{"rule", "a\n\n---\n\nb", lines("a", "", "──────────", "", "b")},
		{"code block", "a\n\n```go\nfunc a() {\n\tb()\n}\n```\nc", lines("a", "", "  go", "  func a() {", "      b()", "  }", "c")},
		{"indented code", "a\n\n    b\n      c", lines("a", "", "  b", "    c")},
		{"table", "| a | bbb |\n|---|---:|\n| cc | d |", lines("a  │ bbb", "───┼────", "cc │   d")},
		{"escapes", `\*a\* 1\. C:\dir`, `*a* 1. C:\dir`},
		{"references", "a &amp; b &lt;c&gt; &copy; &nosuch; &#65;&#x42;&#X43;", "a & b <c> © &nosuch; ABC"},
		{"unsafe references stay", "&#27;[31m &#x9b; &#8206;a &#0;", "&#27;[31m &#x9b; &#8206;a &#0;"},
		{"html", "a <b>c</b>\n\n<div>\nx\n</div>", lines("a <b>c</b>", "", "<div>", "x", "</div>")},
		{"hard break", "a  \nb\\\nc", lines("a", "b\\", "c")},
		{"rule in an item", "1. ---\n2. > a", lines("1. ──────────", "2. │ a")},
		{"empty links", "[a]() [b][] ![](c)", "a [b][] [image] (c)"},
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
		{"table with a tab in a cell", "|a|b|\n|-|-|\n|c\td|e|", lines("| a      | b |", "| -      | - |", "| c    d | e |")},
		{"table with code", "|a|\n|-|\n|`b`|\n|c d|", lines("| a   |", "| -   |", "| `b` |", "| c d |")},
		{"code", "```go\na\n```", lines("  ```go", "  a", "  ```")},
		{"code in a quote", "> ```go\n> a\n> ```\n> b", lines(">   ```go", ">   a", ">   ```", "> b")},
		{"headings", "# a\n## b\n\nc\nd\n===\ne", lines("# a", "## b", "", "c", "d", "===", "", "e")},
		{"heading at the end", "a\n\n# b\n", lines("a", "", "# b")},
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
	src := "# one\n\n## two\n\n### three\n\n|head|\n|-|\n|cell|\n\n**bold *both*** ~~gone~~ `code` [link](https://example.com)\n\n> quote\n\n```sh\nls\n```\n"
	for _, keep := range []bool{false, true} {
		l := Format(src, Options{Width: 80, Keep: keep})
		for text, want := range map[string]Style{
			"one": Bold | Accent, "two": Bold | Accent, "three": Bold, "head": Bold, "cell": 0, "bold": Bold, "both": Bold | Italic,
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

// The marks have the style of what they mark.
func TestStylesOfMarks(t *testing.T) {
	src := "Title\n=====\n\n## a `name`\n\n### *all*\n\n*p **in** q*\n\n**a** *b* ~~c~~ ~d~\n\n|head|\n|----|\n|`cell`|\n\n> ```go\n> x\n> ```\n"
	l := Format(src, Options{Width: 80, Keep: true})
	for text, want := range map[string]Style{
		"Title": Bold | Accent, "=====": Bold | Accent, "**a**": Bold, "*b*": Italic, "~~c~~": Strike, "~d~": Strike,
		"head": Bold, "----": Muted, "`cell`": Code, "`name`": Bold | Accent | Code, "*all*": Bold | Italic, "**in": Italic | Bold, "```go": Block | Muted, "x": Block,
	} {
		if got := spanStyle(t, l, text); got != want {
			t.Errorf("style of %q is %b, want %b", text, got, want)
		}
	}
	if got := l.Lines[len(l.Lines)-1].Spans; got[len(got)-2].Style != Block|Muted {
		t.Errorf("the closing fence is not muted: %+v", got)
	}
}

func TestRead(t *testing.T) {
	src := "- one **two**[three](https://a.b), [d].\n- a phrase that wraps\n\n|x|a cell that wraps|\n|-|-|\n|y|z|\n\n[d]: e"
	var b strings.Builder
	l := Format(src, Options{Width: 16})
	for _, p := range l.Read() {
		b.WriteString(p.Before + p.Text)
		if row := []rune(l.Lines[p.Row].Text()); !strings.HasPrefix(string(row[p.Col:]), p.Text) {
			t.Errorf("%q is not at column %d of %q", p.Text, p.Col, string(row))
		}
	}
	if got, want := b.String(), "one twothree (https://a.b), d.\na phrase that wraps\nx\na cell that wraps\ny\nz\n[d]: e"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// What was added to a text is found too, if it says something.
func TestReadIncludesWhatIsAdded(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"see ![a cat](cat.png) now", "see [image: a cat] (cat.png) now"},
		{"![](cat.png)", "[image] (cat.png)"},
		{"1. a\n1. b\n1. ![c](d)", "1. a\n2. b\n3. [image: c] (d)"},
		{"- a\n- b", "a\nb"},
		{"> a\n\n---\n\nb", "a\nb"},
		{"|a ![some longer words](x) b|cc dd ee|\n|-|-|\n|e|f|", "a [image: some longer words] (x) b\ncc dd ee\ne\nf"},
	} {
		var got strings.Builder
		for _, p := range Format(c.src, Options{Width: 32}).Read() {
			got.WriteString(p.Before + p.Text)
		}
		if got.String() != c.want {
			t.Errorf("%q reads %q, want %q", c.src, got.String(), c.want)
		}
	}
}

// A character that only looks like a mark does not disappear.
func TestWhatIsNotAMarkIsShown(t *testing.T) {
	for _, src := range []string{"```!", "```:", "~~~="} {
		if got := show(Format(src, Options{Width: 80})); got != src {
			t.Errorf("%q is shown as %q", src, got)
		}
	}
	for _, c := range []struct {
		src    string
		hidden string
		want   bool
	}{
		{"a!b", "!", false}, {"![b", "!", true}, {`a\b`, `\`, false}, {`a\*`, `\`, true}, {"a=b", "=", false}, {"a\n==", "==", true},
		{"a:b", ":", false}, {"a-b", "-", false}, {"- b", "-", true}, {"a+b", "+", false}, {"+ b", "+", true}, {"a#b", "#", false}, {"## b", "##", true},
		{"b ##", "##", true}, {"a|b", "|", false}, {"a>b", ">", false}, {"> b", ">", true}, {">>b", ">>", true}, {"a<b", "<", false},
		{"a(b", "(", false}, {"a)b", ")", false}, {"a()b", "()", true}, {"a.b", ".", false},
	} {
		at := strings.Index(c.src, c.hidden)
		h := &hider{d: &document{}, src: c.src, lines: []Line{{Spans: []Span{
			{Start: 0, End: at}, {Start: at + len(c.hidden), End: len(c.src)}}}}}
		if got := h.complete(); got != c.want {
			t.Errorf("%q without %q: complete %v", c.src, c.hidden, got)
		}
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

// nested is a list in a list, and so on.
func nested(levels int) string {
	var b strings.Builder
	for i := range levels {
		b.WriteString(strings.Repeat("  ", i) + "- " + strconv.Itoa(i) + "\n")
	}
	return b.String()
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
		{"prose with marks too", "one two three\n\n```\none two three\n```", Options{Width: 20, Prose: 8, Keep: true}, lines("one two", "three", "", "  ```", "  one two three", "  ```")},
		{"tabs after a marker", "0)\t\t\tabc", Options{Width: 7, Keep: true}, lines("0)", "abc")},
		{"characters that stand for others", strings.Repeat("&amp;", 12), Options{Width: 5}, lines("&&&&&", "&&&&&", "&&")},
		{"accents of their own", "aaae\u0301bbb", Options{Width: 4}, lines("aaae\u0301", "bbb")},
		{"deep lists", nested(11), Options{Width: 80}, lines(
			"• 0", "  • 1", "    • 2", "      • 3", "        • 4", "          • 5", "            • 6", "              • 7",
			"                • 8", "                • 9", "                • 10")},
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
	l := Format("**x**\n\n|a|b|\n|-|-|\n|c|d|extra|", Options{Width: 80})
	if want := lines("x", "", "|a|b|", "|-|-|", "|c|d|extra|"); show(l) != want || l.Reason != Formatted {
		t.Errorf("reason %d, got:\n%s", l.Reason, show(l))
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

func TestTheFirstCharacterHasAPlace(t *testing.T) {
	l := Format("abc", Options{Width: 80})
	first := Range{0, 1}
	if rows := l.Rows(first); len(rows) != 1 || !l.Shows([]Range{first}) {
		t.Errorf("rows %v", rows)
	}
	if got := l.Lines[0].Mark([]Range{first}).Spans[0]; got.Text != "a" || got.Style != Match {
		t.Errorf("marked %+v", got)
	}
	if got := l.Read(); len(got) != 1 || got[0].Text != "abc" {
		t.Errorf("read %+v", got)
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
		if got := l.Shows([]Range{at("docs"), at(s)}); got != want {
			t.Errorf("Shows(%q) = %v", s, got)
		}
	}
	same := "[Docs](Docs)"
	if l := Format(same, Options{Width: 80}); l.Shows([]Range{{7, 11}}) {
		t.Error("an address that is left out counts as shown")
	}
	if !Source(src, 80).Shows([]Range{at("**")}) {
		t.Error("the source shows everything")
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
		"many blanks":      "```go\n" + strings.Repeat("func a() {}\n"+strings.Repeat(" ", 100)+"\n", 2) + strings.Repeat("\n", 600) + "```",
		"long line":        "```go\n" + strings.Repeat("func a() {} ", 300) + "\n```",
	} {
		if got := colored(Format(src, Options{Width: 80})); len(got) != 0 {
			t.Errorf("%s has colors", name)
		}
	}
}

// Names are looked up often: each code block on screen has one.
func TestLanguagesAreFoundByNameAliasAndExtension(t *testing.T) {
	for name, want := range map[string]string{
		"go": "Go", "Go": "Go", "golang": "Go", "py": "Python", "TypeScript": "TypeScript", "tsx": "TypeScript", "mjs": "JavaScript",
		"yml": "YAML", "sh": "Bash", "c++": "C++", "hpp": "C++", "Makefile": "Makefile", "Dockerfile": "Docker",
		"nosuch": "", "": "", "a*": "", "*": "", "[": "",
	} {
		got := ""
		if lexer := lexerFor(name); lexer != nil {
			got = lexer.Config().Name
		}
		if got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
}

func TestMarkTakesWholeCharacters(t *testing.T) {
	src := "xe\u0301y e\u0301\u0301"
	at := func(s string) Range { i := strings.Index(src, s); return Range{i, i + len(s)} }
	for _, c := range []struct {
		matches []Range
		want    string
	}{
		{[]Range{at("xe")}, "xe\u0301"},
		{[]Range{at("\u0301y")}, "e\u0301y"},
		{[]Range{at("e"), at("\u0301")}, "e\u0301"},
		{[]Range{at("y e")}, "y e\u0301\u0301"},
	} {
		line := Source(src, 80).Lines[0].Mark(c.matches)
		var got []string
		for _, s := range line.Spans {
			if s.Style&Match != 0 {
				got = append(got, s.Text)
			}
		}
		if strings.Join(got, "") != c.want || line.Text() != src {
			t.Errorf("%v marks %q in %q", c.matches, got, line.Text())
		}
	}
}
