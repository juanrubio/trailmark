package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/termtext"
)

// sanitizeText strips terminal control and escape sequences from
// log-derived text; see termtext.Sanitize.
func sanitizeText(s string) string { return termtext.Sanitize(s) }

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
