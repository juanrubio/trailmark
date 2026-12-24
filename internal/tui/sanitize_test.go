package tui

import (
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/termtext"
)

func TestSanitizeText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "a\tb\nc", "a\tb\nc"},
		{"CSI", "a \x1b[31mred\x1b[0m b", "a red b"},
		{"OSC ended by BEL", "a\x1b]0;title\x07b", "ab"},
		{"OSC ended by ST", "a\x1b]8;;https://example.invalid\x1b\\link\x1b]8;;\x1b\\b", "alinkb"},
		{"OSC ended by C1 ST", "a\x1b]0;title\u009cb", "ab"},
		{"DCS", "a\x1bPq#0;2;0\x1b\\b", "ab"},
		{"SOS", "a\x1bXhidden\x1b\\b", "ab"},
		{"PM", "a\x1b^hidden\x1b\\b", "ab"},
		{"APC", "a\x1b_hidden\x1b\\b", "ab"},
		{"unterminated OSC", "keep\nbad \x1b]0 oops\nlost 3\nlost 4", "keep\nbad 0 oops\nlost 3\nlost 4"},
		{"unterminated DCS", "a \x1bPrest\nnext", "a rest\nnext"},
		{"OSC spanning lines", "a\x1b]0;one\ntwo\x07b", "a0;one\ntwob"},
		{"OSC cut short by another sequence", "a\x1b]0;x\x1b[31mred", "a0;xred"},
		{"unterminated CSI", "a\x1b[31\nm", "a\nm"},
		{"CSI broken by newline", "a\x1b[\nnext", "a\nnext"},
		{"CSI broken by wide rune", "a\x1b[1é", "aé"},
		{"lone ESC", "a\x1bZb\x1b", "aZb"},
		{"ESC before newline", "a\x1b\nb", "a\nb"},
		{"C0 and DEL", "a\x00\x08\r\x7fb", "ab"},
		{"C1", "a\u0080\u0085\u009b31m\u009fb", "a31mb"},
		{"bidi", "a\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069b", "ab"},
		{"joiner and variation selector kept", "👩\u200d💻 ✔\ufe0f", "👩\u200d💻 ✔\ufe0f"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeText(tc.in); got != tc.want {
				t.Errorf("sanitizeText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func FuzzSanitizeText(f *testing.F) {
	for _, seed := range []string{"a\x1b]0\nb", "\x1b[\n1m", "\x1bP\x1b\n\\", "\u009b\u202e\r\n\t", "\x1b]\x07\x1b\\"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := sanitizeText(in)
		if got, want := strings.Count(out, "\n"), strings.Count(in, "\n"); got != want {
			t.Fatalf("sanitizeText(%q) has %d newlines, want %d", in, got, want)
		}
		for _, r := range out {
			if r != '\n' && r != '\t' && (unicode.IsControl(r) || termtext.IsBidiControl(r)) {
				t.Fatalf("sanitizeText(%q) kept %U", in, r)
			}
		}
	})
}

func TestMemoriesRawLineNumbersMatchSource(t *testing.T) {
	m, loader := memTestModel(t)
	raw := "first\nsecond \x1b]0;open\nthird\x07\nfourth \x1b[\nfifth marker"
	loader.cat = &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-lines", DocumentID: "d-lines", Path: "/fake/lines.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Line numbers", StartLine: 1, EndLine: 5, Text: raw, RawText: raw,
	}}}
	openMemoriesForTest(t, m)
	var got []string
	for _, l := range m.memRawLines(loader.cat.Entries[0], 60) {
		got = append(got, ansi.Strip(l.text))
	}
	want := []string{"1 first", "2 second 0;open", "3 third", "4 fourth ", "5 fifth marker"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("raw lines = %q, want %q", got, want)
	}
}

func TestExpandTabs(t *testing.T) {
	for in, want := range map[string]string{
		"\tx": "    x", "  \tx": "    x", "abcd\tx": "abcd    x",
		"a\n\t\tb": "a\n        b", "架\tx": "架  x", "none": "none",
	} {
		if got := expandTabs(in); got != want {
			t.Errorf("expandTabs(%q) = %q, want %q", in, got, want)
		}
	}
}
