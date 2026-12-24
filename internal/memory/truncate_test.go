package memory_test

import (
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/memory"
)

func TestTruncationEndsOnAWholeCharacter(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		limit   int64
		want    string // text read
		invalid bool
	}{
		"cut after one of two bytes":  {"abcé tail", 4, "abc", false},
		"cut after two of three":      {"ab€ tail", 4, "ab", false},
		"cut after three of four":     {"a😀 tail", 4, "a", false},
		"whole character at the cut":  {"ab€ tail", 5, "ab€", false},
		"invalid byte at the cut":     {"abc\xff tail", 4, "abc�", true},
		"invalid byte before the cut": {"a\xffcé tail", 4, "a�c", true},
		"stray continuation bytes":    {"ab\x80\x80 tail", 4, "ab�", true},
		"short file ending mid-rune":  {"ab\xc3", 10, "ab�", true},
	} {
		root := linkedTemp(t)
		writeFile(t, root+"/n.md", tc.content)
		cat := load(t, memory.Options{Roots: claudeRoots(root), MaxFileBytes: tc.limit})
		if len(cat.Entries) != 1 || len(cat.Documents) != 1 {
			t.Fatalf("%s: %+v", name, cat.Documents)
		}
		if got := cat.Entries[0].RawText; got != tc.want {
			t.Errorf("%s: read %q, want %q", name, got, tc.want)
		}
		if got := strings.Contains(cat.Documents[0].StatusDetail, "non-UTF-8"); got != tc.invalid {
			t.Errorf("%s: detail %q", name, cat.Documents[0].StatusDetail)
		}
	}
}
