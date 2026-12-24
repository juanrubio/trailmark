// Package termtext turns text from logs into text that is safe to show
// in a terminal.
package termtext

import (
	"strings"
	"unicode/utf8"
)

const esc = 0x1b

// Sanitize strips terminal control and escape sequences from
// log-derived text. Newlines and tabs survive; everything that
// could move the cursor, restyle the terminal, reorder text, or
// emit OSC payloads is removed. A sequence never extends past the
// end of its line, so the output has the same lines as the input.
func Sanitize(s string) string {
	if isPlain(s) {
		return s
	}
	var out strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == esc:
			i += escapeLen(runes[i:]) - 1
		case r == '\n' || r == '\t':
			out.WriteRune(r)
		case isControl(r) || IsBidiControl(r):
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// isPlain reports text that Sanitize returns as it is. Searches read
// every stored message through it, so ASCII is checked by the byte.
func isPlain(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 && c != '\n' && c != '\t' || c >= 0x7f {
			return strings.IndexFunc(s[i:], needsCare) < 0
		}
	}
	return true
}

// needsCare reports a rune that Sanitize may drop. An invalid byte
// reads as RuneError and comes out as that character.
func needsCare(r rune) bool {
	return r != '\n' && r != '\t' && (isControl(r) || IsBidiControl(r)) || r == utf8.RuneError
}

func isControl(r rune) bool { return r < 0x20 || r >= 0x7f && r <= 0x9f }

// escapeLen is the number of runes to drop for the sequence starting
// at seq[0], an ESC. Where a sequence is unfinished, only the part
// that is certainly control syntax is dropped.
func escapeLen(seq []rune) int {
	if len(seq) < 2 {
		return 1
	}
	switch seq[1] {
	case '[': // CSI: parameters and intermediates, then a final byte
		i := 2
		for i < len(seq) && seq[i] >= 0x20 && seq[i] <= 0x3f {
			i++
		}
		if i < len(seq) && seq[i] >= 0x40 && seq[i] <= 0x7e {
			i++
		}
		return i
	case ']': // OSC
		return stringSequenceLen(seq, true)
	case 'P', 'X', '^', '_': // DCS, SOS, PM, APC
		return stringSequenceLen(seq, false)
	}
	return 1
}

// stringSequenceLen measures a sequence that carries a payload up to
// a string terminator (ESC \ or U+009C; also BEL for OSC). Without
// a terminator on the same line only the two-rune introducer is
// dropped, leaving the payload as visible text.
func stringSequenceLen(seq []rune, bellEnds bool) int {
	for i := 2; i < len(seq); i++ {
		switch {
		case seq[i] == 0x9c || (bellEnds && seq[i] == 0x07):
			return i + 1
		case seq[i] == esc && i+1 < len(seq) && seq[i+1] == '\\':
			return i + 2
		case seq[i] == esc || seq[i] == '\n':
			return 2
		}
	}
	return 2
}

// IsBidiControl reports the embedding, override, and isolate
// characters that can display text in an order other than the one
// recorded. Joiners and variation selectors are not among them.
func IsBidiControl(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
