package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
)

// pendingCopy is one copy running as a command, and what may still
// be told about it when it finishes.
type pendingCopy struct {
	text    string
	current func() bool // the item it was started from is still shown
	done    func(state string)
	// before makes what the text needs, or is nil. If it fails, nothing
	// is copied, and failed says so.
	before func() error
	failed func(err error) tea.Cmd
}

// Outcomes of a copy. "sent" means only that the text was written to
// the terminal, which gives no reply.
const (
	copyCopied   = "copied"
	copySent     = "sent"
	copyFailed   = "failed"
	copyTooLarge = "toolarge"
)

// maxTerminalClipboard is the most text whose OSC 52 sequence, base64
// plus 8 bytes of framing, stays within the 100,000 bytes hterm
// accepts (libapps hterm/etc/osc52.sh).
const maxTerminalClipboard = 74994

const (
	sentNotice     = "Sent to the terminal clipboard (OSC 52); it may need terminal support."
	failedNotice   = "Copy failed: the clipboard is unavailable."
	tooLargeNotice = "Copy failed: no clipboard helper, and the text is over the terminal limit of 74,994 bytes."
)

// terminalFallback hands text no helper took to the terminal. Only
// text without control or escape sequences goes there, and never an
// empty string, which would clear the clipboard.
func terminalFallback(text string) (string, tea.Cmd) {
	switch {
	case len(text) > maxTerminalClipboard:
		return copyTooLarge, nil
	case text == "" || text != sanitizeText(text):
		return copyFailed, nil
	}
	return copySent, tea.SetClipboard(text)
}

// copyStatus is the notice shown under text being copied by hand.
func copyStatus(state string) string {
	const byHand = " Select the text above and copy it manually."
	switch state {
	case copySent:
		return sentNotice + " If pasting gives nothing, select the text above and copy it manually."
	case copyTooLarge:
		return tooLargeNotice + byHand
	}
	return failedNotice + byHand
}

// selectableState reports whether the text must stay selectable.
func selectableState(state string) bool {
	return state == copyFailed || state == copySent || state == copyTooLarge
}

type copyDoneMsg struct {
	seq    int
	copy   pendingCopy
	before error // of the copy's before
	err    error
}

// startCopy runs the clipboard helpers off the update path, which
// they can hold for seconds.
func (m *appModel) startCopy(c pendingCopy) tea.Cmd {
	m.copySeq++
	m.copying = true
	seq, copier := m.copySeq, m.deps.copier
	return func() tea.Msg {
		if c.before != nil {
			if err := c.before(); err != nil {
				return copyDoneMsg{seq: seq, copy: c, before: err}
			}
		}
		return copyDoneMsg{seq: seq, copy: c, err: copier.Copy(c.text)}
	}
}

// finishCopy reports a result unless a newer copy replaced it or its
// item is no longer shown.
func (m *appModel) finishCopy(msg copyDoneMsg) tea.Cmd {
	if msg.seq != m.copySeq {
		return nil
	}
	m.copying = false
	if !msg.copy.current() {
		return nil
	}
	if msg.before != nil {
		return msg.copy.failed(msg.before)
	}
	state, cmd := copyCopied, tea.Cmd(nil)
	if msg.err != nil {
		state, cmd = terminalFallback(msg.copy.text)
	}
	msg.copy.done(state)
	return cmd
}

// pendingState is the sheet or preview state while a copy runs. A
// view with selectable text stays as it is, keeping it in place.
func pendingState(state string) string {
	if state == "" || state == "copied" {
		return "copying"
	}
	return state
}

func (m *appModel) copySheet() tea.Cmd {
	sheet := m.sheet
	m.sheetState = pendingState(m.sheetState)
	return m.startCopy(pendingCopy{
		before: m.opening.request.before,
		failed: func(err error) tea.Cmd {
			m.sheetState = ""
			return m.sheetFailed(err, "Nothing was copied")
		},
		text:    sheet.Command,
		current: func() bool { return m.overlay == overlaySheet && m.sheet == sheet },
		done:    func(state string) { m.sheetState = state },
	})
}

func (m *appModel) copyPreviewed() tea.Cmd {
	item := m.copyPreview
	m.copyState = pendingState(m.copyState)
	return m.startCopy(pendingCopy{
		text:    item.text,
		current: func() bool { return m.overlay == overlayCopyPreview && m.copyPreview == item },
		done:    func(state string) { m.copyState = state },
	})
}

// copyItem is one entry in the copy menu with its exact payload.
type copyItem struct {
	label     string
	text      string
	available bool
	reason    string // why an unavailable item cannot be copied
}

// contextItem builds a payload of session or memory content: log text
// with terminal control sequences removed. The preview and the
// clipboard both use this one string.
func contextItem(label, payload string) copyItem {
	return copyItem{label: label, text: sanitizeText(payload), available: true}
}

// directoryItem copies a path exactly or not at all.
func directoryItem(dir string) copyItem {
	if continuation.HasUnsafeRunes(dir) {
		return copyItem{label: "Copy directory (unavailable)",
			reason: "Not copied: this directory path contains control or bidirectional characters, and removing them could name another directory."}
	}
	return copyItem{label: "Copy directory", text: dir, available: dir != ""}
}

// copyItems builds the copy menu entries for the selected session.
// Payloads show provenance before anything is copied.
func (m *appModel) buildCopyItems(row index.SessionRow, ov *index.Overview) []copyItem {
	items := []copyItem{directoryItem(row.CWD)}
	if ov == nil {
		items = append(items,
			copyItem{label: "Copy initial request (unavailable)"},
			copyItem{label: "Copy latest exchange (unavailable)"})
		return items
	}
	header := provenanceHeader(row)
	if ov.Initial.Text != "" {
		items = append(items, contextItem("Copy initial request",
			header+"\n\n"+excerptBlock("Initial request", ov.Initial)))
	} else {
		items = append(items, copyItem{label: "Copy initial request (unavailable)"})
	}
	var blocks []string
	if ov.LatestUserEx.Text != "" {
		blocks = append(blocks, excerptBlock("Latest user message", ov.LatestUserEx))
	}
	if ov.LatestAsstEx.Text != "" {
		blocks = append(blocks, excerptBlock("Latest agent reply", ov.LatestAsstEx))
	}
	if len(blocks) > 0 {
		items = append(items, contextItem("Copy latest exchange",
			header+"\n\n"+strings.Join(blocks, "\n\n")))
	} else {
		items = append(items, copyItem{label: "Copy latest exchange (unavailable)"})
	}
	return items
}

func provenanceHeader(row index.SessionRow) string {
	id := row.ID
	if id == "" {
		id = "unavailable"
	}
	return fmt.Sprintf("Provider: %s\nSession: %s\nSource: %s", providerLabel(row.Provider), id, row.SourcePath)
}

func excerptBlock(label string, ex index.Excerpt) string {
	loc := fmt.Sprintf("line %d", ex.Line)
	if ex.RecordID != "" {
		loc += ", record " + ex.RecordID
	}
	if ex.Timestamp != nil {
		loc += ", " + ex.Timestamp.Format("2006-01-02 15:04")
	}
	return fmt.Sprintf("%s (%s):\n%s", label, loc, ex.Text)
}
