package tui

import (
	"regexp"
	"strings"
)

// snippetLine makes an index snippet safe for one line. The index
// puts "[" before each match, so an ESC just ahead of one reads as
// the start of a control sequence that would swallow the match; such
// pairs are dropped before sanitizing.
func snippetLine(snippet, query string) string {
	snippet = strings.ReplaceAll(snippet, "\x1b[[", "[")
	for _, term := range queryTerms(query) {
		before := regexp.MustCompile(`(?i)\x1b\[(` + regexp.QuoteMeta(term) + `)`)
		snippet = before.ReplaceAllString(snippet, "[$1")
	}
	return oneLine(snippet)
}
