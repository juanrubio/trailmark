package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// copying opens a view that can copy and presses the copy key without
// delivering the result.
func copying(t *testing.T, m *appModel, keys ...string) tea.Cmd {
	t.Helper()
	for _, k := range keys[:len(keys)-1] {
		send(m, k)
	}
	cmd := press(m, keys[len(keys)-1])
	if cmd == nil {
		t.Fatalf("%v: copying must be a command", keys)
	}
	return cmd
}

func TestCopyingRunsOutsideTheUpdateLoop(t *testing.T) {
	for name, keys := range map[string][]string{
		"sheet":   {"r", "enter"},
		"preview": {"c", "enter", "enter"},
	} {
		m := testModel(t)
		fake := m.deps.copier.(*fakeClipboard)
		cmd := copying(t, m, keys...)
		if fake.text != "" {
			t.Fatalf("%s: copied on the update path", name)
		}
		if view := m.View().Content; !strings.Contains(view, "Copying…") || strings.Contains(view, "Copied to") {
			t.Errorf("%s: pending view:\n%s", name, view)
		}
		m.Update(cmd())
		if view := m.View().Content; fake.text == "" || !strings.Contains(view, "to the clipboard.") {
			t.Errorf("%s: result not shown:\n%s", name, view)
		}
	}
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note")
	fake := m.deps.copier.(*fakeClipboard)
	cmd := copying(t, m, "c")
	if fake.text != "" || strings.Contains(m.mem.notice, "Copied") {
		t.Fatal("memory copy ran on the update path")
	}
	m.Update(cmd())
	if fake.text == "" || !strings.Contains(m.mem.notice, "Copied") {
		t.Errorf("memory result not shown: %q", m.mem.notice)
	}
}

func TestLateCopyResultDoesNotMarkAnotherItem(t *testing.T) {
	// The sheet was closed and another one opened.
	m := testModel(t)
	cmd := copying(t, m, "r", "enter")
	send(m, "esc")
	send(m, "n")
	m.Update(cmd())
	if m.sheetState != "" {
		t.Errorf("new sheet shows %q", m.sheetState)
	}

	// Another preview was opened.
	m = testModel(t)
	cmd = copying(t, m, "c", "enter", "enter")
	send(m, "esc")
	send(m, "k")
	send(m, "enter")
	m.Update(cmd())
	if m.copyState != "" {
		t.Errorf("new preview shows %q", m.copyState)
	}

	// A newer copy is running; the older result must not speak for it.
	m = testModel(t)
	first := copying(t, m, "r", "enter")
	second := copying(t, m, "enter")
	m.Update(first())
	if m.sheetState == "copied" {
		t.Error("older copy reported for the newer one")
	}
	m.Update(second())
	if m.sheetState != "copied" {
		t.Errorf("state = %q", m.sheetState)
	}

	// Another memory was selected.
	m, _ = memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note")
	cmd = copying(t, m, "c")
	send(m, "j")
	if e, _ := m.mem.selectedEntry(); e.ID == "e-note" {
		send(m, "k")
	}
	m.Update(cmd())
	if m.mem.notice != "" {
		t.Errorf("another entry shows %q", m.mem.notice)
	}
}
