package markdown

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/termtext"
)

// pieces are put together at random to make texts that mix everything.
var pieces = []string{
	"a", "word ", "é", "日本", "👩‍👩‍👧", " ", "  ", "    ", "\t", "\n", "\n\n", "\n  ", "\n    ", "\\", "\\\n", "  \n",
	"# ", "## ", "\n===\n", "\n---\n", "***", "- ", "* ", "+ ", "1. ", "7) ", "10. ", "- [ ] ", "- [x] ", "> ", ">> ", "\n> ",
	"*", "**", "_", "__", "~", "~~", "`", "``", "```", "```go\n", "\n```\n", "~~~\n", "|", " | ", "|a|b|\n|-|:-:|\n|c|d|\n", "\\|", "\n|-|-|\n",
	"[", "]", "(", ")", "![", "](", "[a](b)", "[a](https://example.com \"t\")", "[a][b]", "[b]: https://example.com 'x'\n", "\n[c]: <d>\n",
	"<", ">", "<b>", "</b>", "<div>\n", "<!-- x -->", "<https://example.com>", "https://example.com/a_b", "www.example.com", "a@example.com",
	"&amp;", "&lt;", "&#65;", "&#27;", "&", ";", "!", "\"", "'", "0", "42", "$x$", "=", ":",
}

func randomText(r *rand.Rand) string {
	var b strings.Builder
	for range 1 + r.Intn(30) {
		b.WriteString(pieces[r.Intn(len(pieces))])
	}
	return termtext.Sanitize(b.String())
}

// markerWidth is the widest thing that is never split: the number of a
// list item.
const markerWidth = 12

// checkLayout fails if a layout loses, changes or invents text, or if a
// row is too wide.
func checkLayout(t *testing.T, src string, o Options, l *Layout) {
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s\noptions %+v, reason %d\nsource %q\nshown:\n%s", fmt.Sprintf(format, args...), o, l.Reason, src, show(l))
	}
	shown := make([]bool, len(src))
	for i, line := range l.Lines {
		if w := ansi.StringWidth(line.Text()); w > max(o.Width, markerWidth) && !strings.ContainsFunc(line.Text(), func(r rune) bool { return r > 0x2e80 }) {
			fail("row %d is %d cells wide", i, w)
		}
		if strings.ContainsAny(line.Text(), "\n\r\t\x1b") {
			fail("row %d has a control character: %q", i, line.Text())
		}
		for j, s := range line.Spans {
			if j > 0 {
				before := line.Spans[j-1]
				if s.Start > before.End && before.Start >= 0 && strings.TrimSpace(src[before.End:s.Start]) == "" &&
					!strings.HasSuffix(before.Text, " ") && !strings.HasPrefix(s.Text, " ") {
					fail("no space is left between %q and %q", before.Text, s.Text)
				}
			}
			if s.Start < 0 {
				if strings.ContainsFunc(s.Text, unicode.IsLetter) && !strings.Contains("[image: ", s.Text) {
					fail("%q is not in the source", s.Text)
				}
				continue
			}
			if s.Start > s.End || s.End > len(src) {
				fail("span %q has the range %d to %d", s.Text, s.Start, s.End)
			}
			if !s.Atom && s.Text != src[s.Start:s.End] {
				fail("span %q stands for %q", s.Text, src[s.Start:s.End])
			}
			for j := s.Start; j < s.End; j++ {
				if shown[j] && !s.Atom && src[j] > ' ' {
					fail("%q is shown twice", src[s.Start:s.End])
				}
				shown[j] = true
			}
		}
	}
	for i, r := range src {
		if shown[i] || unicode.IsSpace(r) {
			continue
		}
		if o.Keep || l.Reason != Formatted {
			fail("%q at %d is not shown", r, i)
		}
		if isWord(r) && !unicode.IsDigit(r) && !strings.Contains(show(l), string(r)) {
			fail("the letter %q at %d is not shown", r, i)
		}
	}
}

func checkAll(t *testing.T, src string) {
	t.Helper()
	for _, width := range []int{1, 7, 20, 60, 200} {
		for _, keep := range []bool{false, true} {
			for _, join := range []bool{false, true} {
				o := Options{Width: width, Prose: 100, Keep: keep, Join: join}
				checkLayout(t, src, o, Format(src, o))
			}
		}
		checkLayout(t, src, Options{Width: width, Keep: true}, Source(src, width))
	}
}

func TestNothingIsLost(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	formatted := 0
	const texts = 2000
	for range texts {
		src := randomText(r)
		checkAll(t, src)
		if Format(src, Options{Width: 80}).Reason == Formatted {
			formatted++
		}
	}
	// Showing the source is the way out, not the rule.
	if formatted < texts*99/100 {
		t.Errorf("%d of %d texts are formatted", formatted, texts)
	}
}

func FuzzNothingIsLost(f *testing.F) {
	r := rand.New(rand.NewSource(2))
	for range 50 {
		f.Add(randomText(r))
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) < 4<<10 {
			checkAll(t, termtext.Sanitize(src))
		}
	})
}

// slowTexts take a Markdown parser long for their size.
func slowTexts(n int) map[string]string {
	texts := map[string]string{
		"nested brackets": strings.Repeat("[", n/2) + strings.Repeat("]", n/2),
		"nested links":    strings.Repeat("[", n/6) + "a" + strings.Repeat("](b)", n/6),
		"nested quotes":   strings.Repeat(">", n/2) + strings.Repeat("\na", n/4),
		"wide table":      strings.Repeat("|a", n/8) + "\n" + strings.Repeat("|-", n/8) + "\n" + strings.Repeat("a\n", n/4),
		"long table":      strings.Repeat("|a", 400) + "\n" + strings.Repeat("|-", 400) + "\n" + strings.Repeat("a\n", n/2),
		"many columns":    strings.Repeat("|a", n/4) + "\n" + strings.Repeat("|-", n/4),
	}
	for _, p := range [][2]string{{"*a ", " a*"}, {"*a **", "** b*"}, {"~~a ", " a~~"}, {"_a ", " a_"}, {"*[a", "](b)*"}} {
		k := n / len(p[0]+p[1])
		texts[fmt.Sprintf("nested %q", p[0])] = strings.Repeat(p[0], k) + "x" + strings.Repeat(p[1], k)
	}
	for _, p := range []string{
		"[a](", "![a](b", "*a_ ", "*a**a ", "~a~~b ", "[", "[]", "[a]", "[a", "[a][b]", "[a]: b\n", "[a]: <b\n", "**a *b ",
		"<a ", "<", "<!--", "<?", "`a``", "> ", ">", "- ", "+ - ", "1. ", "- a\n", "&", "&amp;", "\\", "a|", "|", "http://a.b(", "a@", "a", "a ", "日", "\t", "\n",
	} {
		texts[fmt.Sprintf("%q", p)] = strings.Repeat(p, n/len(p))
	}
	return texts
}

// TestSlowTextsAreCutShort uses the clock. The work that is counted
// stays under 100 ms on an ordinary computer; the test leaves room for a
// slow one. Without a limit some of these take minutes.
func TestSlowTextsAreCutShort(t *testing.T) {
	limit := 300 * time.Millisecond
	if raceEnabled {
		limit *= 15
	}
	for _, n := range []int{16 << 10, maxSize - 100} {
		for name, src := range slowTexts(n) {
			for _, keep := range []bool{false, true} {
				best := time.Hour
				for range 3 {
					start := time.Now()
					Format(src, Options{Width: 80, Keep: keep})
					if best = min(best, time.Since(start)); best < limit {
						break
					}
				}
				if best > limit {
					t.Errorf("%s, %d bytes, keep %v: %v", name, n, keep, best.Round(time.Millisecond))
				}
			}
		}
	}
}

// Ordinary texts are formatted also when they are long.
func TestOrdinaryLongTextsAreFormatted(t *testing.T) {
	for name, line := range map[string]string{
		"log":   "2026-12-29 ERROR [worker] request_id=abc_def_12 failed: see (stack) for details\n",
		"words": "ok\n",
		"prose": "The worker **retries** each `upload` and *records* the [result](https://example.com/a_b).\n",
		"json":  "{\"a_b\": [1, 2, \"x\"], \"c\": null}\n",
		"quote": "> a line that was quoted\n",
		"list":  "- a point with `code` in it\n",
		"table": "|c|d|\n",
	} {
		src := strings.Repeat(line, 100_000/len(line))
		if name == "table" {
			src = "|a|b|\n|-|-|\n" + src[:50_000]
		}
		for _, keep := range []bool{false, true} {
			if l := Format(src, Options{Width: 80, Keep: keep}); l.Reason != Formatted {
				t.Errorf("%s, keep %v: reason %d", name, keep, l.Reason)
			}
		}
	}
}

func TestLargeTextsAreShownAsWritten(t *testing.T) {
	if l := Format(strings.Repeat("*a* ", maxSize/4+1), Options{Width: 80}); l.Reason != TooLarge {
		t.Errorf("reason %d", l.Reason)
	}
	l := Format(strings.Repeat("|a", 1000)+"\n"+strings.Repeat("|-", 1000)+"\n"+strings.Repeat("a\n", 1000), Options{Width: 80})
	if l.Reason != TooSlow || !strings.Contains(show(l), "|-|-") {
		t.Errorf("reason %d", l.Reason)
	}
}
