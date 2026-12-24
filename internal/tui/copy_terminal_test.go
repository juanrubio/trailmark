package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// failingCopy delivers a copy command's result to a model without a
// working helper, returning what would be written to the terminal.
func failingCopy(t *testing.T, m *appModel, k string) tea.Cmd {
	t.Helper()
	m.deps.copier.(*fakeClipboard).err = errFakeClipboard
	cmd := press(m, k)
	if cmd == nil {
		t.Fatal("copying must be a command")
	}
	_, out := m.Update(cmd())
	return out
}

func assertSentToTerminal(t *testing.T, cmd tea.Cmd, want string) {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing sent to the terminal")
	}
	msg := cmd()
	if got := fmt.Sprintf("%T", msg); got != "tea.setClipboardMsg" {
		t.Fatalf("sent %s, want the clipboard message", got)
	}
	if got := fmt.Sprint(msg); got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func assertOnlySaysSent(t *testing.T, m *appModel) {
	t.Helper()
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Sent to the terminal") || !strings.Contains(view, "terminal support") {
		t.Errorf("does not say the text was sent:\n%s", view)
	}
	for _, claim := range []string{"Copied", "copied to the clipboard."} {
		if strings.Contains(view, claim) {
			t.Errorf("claims success:\n%s", view)
		}
	}
}

func TestCommandFallsBackToTheTerminalClipboard(t *testing.T) {
	m := testModel(t)
	send(m, "n")
	cmd := failingCopy(t, m, "c")
	assertSentToTerminal(t, cmd, m.sheet.Command)
	assertOnlySaysSent(t, m)
	if !strings.Contains(m.View().Content, m.sheet.Command) {
		t.Error("command is no longer selectable on one line")
	}
}

func TestPreviewFallsBackToTheTerminalClipboard(t *testing.T) {
	m := testModel(t)
	send(m, "c")
	send(m, "enter")
	cmd := failingCopy(t, m, "enter")
	assertSentToTerminal(t, cmd, m.copyPreview.text)
	assertOnlySaysSent(t, m)
}

func TestMemoryFallbackKeepsTheTextSelectable(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note")
	cmd := failingCopy(t, m, "c")
	if m.overlay != overlayCopyPreview {
		t.Fatal("memory text is not shown for manual selection")
	}
	assertSentToTerminal(t, cmd, m.copyPreview.text)
	assertOnlySaysSent(t, m)
	send(m, "esc")
	if m.overlay != overlayNone || !m.memoriesOpen() {
		t.Error("Esc must return to Memories")
	}
}

func TestTerminalClipboardSizeLimit(t *testing.T) {
	// hterm ignores OSC 52 sequences longer than 100,000 bytes.
	if n := len(ansi.SetSystemClipboard(strings.Repeat("x", maxTerminalClipboard))); n > 100000 {
		t.Errorf("largest sequence is %d bytes", n)
	}
	if n := len(ansi.SetSystemClipboard(strings.Repeat("x", maxTerminalClipboard+1))); n <= 100000 {
		t.Errorf("limit is lower than needed: %d", n)
	}
	for size, sends := range map[int]bool{maxTerminalClipboard: true, maxTerminalClipboard + 1: false} {
		m := testModel(t)
		send(m, "c")
		send(m, "enter")
		m.copyPreview.text = strings.Repeat("x", size)
		cmd := failingCopy(t, m, "enter")
		if (cmd != nil) != sends {
			t.Errorf("%d bytes: sent = %v", size, cmd != nil)
		}
		if view := m.View().Content; !sends && !strings.Contains(view, "74,994 bytes") {
			t.Errorf("no reason for skipping:\n%s", view)
		}
	}
}

func TestOnlyCleanTextReachesTheTerminal(t *testing.T) {
	for _, text := range []string{"", "cd '/a\x1b]52;c;eA==\x07'"} {
		m := testModel(t)
		send(m, "c")
		send(m, "enter")
		m.copyPreview.text = text
		if cmd := failingCopy(t, m, "enter"); cmd != nil {
			t.Errorf("%q was sent to the terminal", text)
		}
	}
}
