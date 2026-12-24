package termtext

import (
	"strings"
	"testing"
)

// Text without anything to strip skips the full pass, which must not
// change what comes out, wherever the first special character is.
func TestSanitizeStripsAtAnyPosition(t *testing.T) {
	plain := "tab\t line\n é 日本 👩‍👧 ️ "
	if got := Sanitize(plain); got != plain {
		t.Errorf("plain text = %q", got)
	}
	for drop, want := range map[string]string{
		"\x1b[1;31m": "", "\x1b]0;title\x07": "", "\x00": "", "\r": "", "\x7f": "",
		"\u0085": "", "\u202e": "", "\u2069": "", "\xff": "\ufffd",
	} {
		for _, around := range []string{"", "ascii", "日本", "é ascii"} {
			for _, text := range []string{drop + around, around + drop, around + drop + around} {
				if got := Sanitize(text); got != strings.ReplaceAll(text, drop, want) {
					t.Errorf("%q = %q", text, got)
				}
			}
		}
	}
}
