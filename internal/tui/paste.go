package tui

import (
	"strings"
	"unicode"
)

var pasteBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ", "\u2028", " ", "\u2029", " ")

// pasteText flattens pasted text to one line and drops escape
// sequences and control characters; every input is single-line.
func pasteText(s string) string {
	// A copied line usually brings its final break with it.
	s = strings.Trim(s, "\r\n\u2028\u2029")
	// Breaks go first: sanitizeText would drop a bare carriage return.
	s = sanitizeText(pasteBreaks.Replace(s))
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// insertText appends text to whichever input owns typing, following
// the same precedence as onKey. Without an active input it does
// nothing, so pasted text can never act as shortcuts.
func (m *appModel) insertText(text string) {
	if text == "" {
		return
	}
	switch {
	case m.overlay == overlayFilter:
		m.filterText += text
		m.afterListFilterEdit()
	case m.projectSelectorOpen():
		m.selQuery += text
		m.selectFirstMatch()
	case m.overlay != overlayNone || m.chooseIndexingScope:
	case m.settings != nil:
		if m.settings.mode == "input" {
			m.settings.input += text
		}
	case m.memoriesOpen():
		m.mem.insertText(text)
	case m.tmux != nil:
		if m.tmux.filtering {
			m.tmux.filter += text
			m.tmux.sel = 0
		}
	case m.initialIndexing:
	case m.transcript != nil:
		if m.transcript.searching {
			m.transcript.query += text
		}
	case m.search != nil && !m.search.peeking:
		if m.search.editing {
			m.search.query += text
		}
	case (m.focus == focusOverview || m.overviewOpen) && m.overviewFind.editing:
		m.overviewFind.draft += text
	}
}
