package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/index"
)

// skippedFirstRun is an empty index whose scope choice was skipped.
func skippedFirstRun(t *testing.T, scans *int) (*appModel, *scopeTestStore) {
	t.Helper()
	store := &scopeTestStore{}
	rescan := func(context.Context) ([]index.SessionRow, []string, error) {
		*scans++
		return nil, nil, nil
	}
	startup := func() tea.Msg { *scans++; return scanDoneMsg{} }
	m := newModel(context.Background(), dataDeps{settings: store, rescan: rescan}, startup, "", "", nil)
	m.width, m.height = 100, 30
	send(m, "esc")
	return m, store
}

func TestSettingsAsksForScopeBeforeFirstScan(t *testing.T) {
	for name, act := range map[string]func(m *appModel) tea.Cmd{
		"R": func(m *appModel) tea.Cmd {
			_, cmd := m.Update(key("R"))
			return cmd
		},
		"add root": func(m *appModel) tea.Cmd {
			send(m, "a")
			m.insertText("/fictional/logs")
			_, cmd := m.Update(key("enter"))
			return cmd
		},
	} {
		scans := 0
		m, _ := skippedFirstRun(t, &scans)
		send(m, ",")
		cmd := act(m)
		runScopeCommand(cmd)
		if scans != 0 || !m.chooseIndexingScope || m.initialIndexing {
			t.Fatalf("%s: scans=%d choosing=%v indexing=%v", name, scans, m.chooseIndexingScope, m.initialIndexing)
		}
		if view := m.View().Content; !strings.Contains(view, "Choose initial indexing scope") {
			t.Errorf("%s: choice not shown:\n%s", name, view)
		}
		// Choosing now scans once, and the screen ends with the scan.
		_, cmd = m.Update(key("enter"))
		if !m.initialIndexing {
			t.Fatalf("%s: choosing did not start the first scan", name)
		}
		m.Update(scanDoneMsg{})
		if m.initialIndexing {
			t.Errorf("%s: stuck on Initial indexing", name)
		}
	}
}

// A rescan made while a scope was saved leaves its token behind.
func TestFirstScanEndsAfterAnEarlierRescan(t *testing.T) {
	scans := 0
	m, _ := skippedFirstRun(t, &scans)
	m.initialScanID = 3
	m.chooseIndexingScope = true
	send(m, "enter")
	m.Update(scanDoneMsg{})
	if m.initialIndexing {
		t.Error("stuck on Initial indexing")
	}
}
