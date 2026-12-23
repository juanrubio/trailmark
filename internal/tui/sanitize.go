package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const esc = 0x1b

// sanitizeText strips terminal control and escape sequences from
// log-derived text. Newlines and tabs survive; everything that
// could move the cursor, restyle the terminal, reorder text, or
// emit OSC payloads is removed. A sequence never extends past the
// end of its line, so the output has the same lines as the input.
func sanitizeText(s string) string {
	var out strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == esc:
			i += escapeLen(runes[i:]) - 1
		case r == '\n' || r == '\t':
			out.WriteRune(r)
		case r < 0x20 || (r >= 0x7f && r <= 0x9f) || isBidiControl(r):
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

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

// isBidiControl reports the embedding, override, and isolate
// characters that can display text in an order other than the one
// recorded. Joiners and variation selectors are not among them.
func isBidiControl(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// oneLine makes log-derived text safe for a single-line field. Apply
// it before truncating: a tab measures as zero cells but is drawn
// wider, and a newline adds a row.
func oneLine(s string) string {
	return lineBreakers.Replace(sanitizeText(s))
}

var lineBreakers = strings.NewReplacer("\n", " ", "\t", " ")

// expandTabs replaces tabs with spaces up to the next four-cell stop,
// which is also how Markdown reads them, so the block structure is
// unchanged. Glamour measures a tab as zero cells, and lines holding
// one would overflow the pane.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var out strings.Builder
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		column := 0
		for j, part := range strings.Split(line, "\t") {
			if j > 0 {
				n := 4 - column%4
				out.WriteString("    "[:n])
				column += n
			}
			out.WriteString(part)
			column += ansi.StringWidth(part)
		}
	}
	return out.String()
}
