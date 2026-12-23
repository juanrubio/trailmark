package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

func withNewSession() []index.SessionRow {
	return append([]index.SessionRow{{SourcePath: "/logs/new.jsonl", Provider: model.ProviderCodex, ID: "new1", Purpose: "Newly written session", CWD: "/home/dev/repos/trailmark", LastActivity: at(15, 11)}}, fixtureSessions()...)
}

// refreshModel counts rescans; each returns the fixtures plus a new session.
func refreshModel(t *testing.T) (*appModel, *int) {
	t.Helper()
	m := testModel(t)
	scans := new(int)
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) {
		*scans++
		return withNewSession(), nil, nil
	}
	return m, scans
}

func pressR(m *appModel) tea.Cmd {
	_, cmd := m.Update(key("R"))
	return cmd
}

func TestRefreshKeyRescansOnceAndKeepsPosition(t *testing.T) {
	for _, view := range []string{"list", "overview"} {
		m, scans := refreshModel(t)
		m.harness, m.filterText = model.ProviderCodex, "investigat"
		m.sel = 1
		m.refreshDetail()
		if view == "overview" {
			send(m, "enter")
		}
		before, _ := m.selected()
		cmd := pressR(m)
		if cmd == nil {
			t.Fatalf("%s: R did not start a rescan", view)
		}
		if pressR(m) != nil || pressR(m) != nil {
			t.Fatalf("%s: repeated R queued another scan", view)
		}
		send(m, "k") // other keys keep the status up
		send(m, "j")
		if got := ansi.Strip(m.View().Content); !strings.Contains(got, "Refreshing sessions…") {
			t.Fatalf("%s: no refresh status:\n%s", view, got)
		}
		m.Update(cmd())
		after, _ := m.selected()
		if *scans != 1 || m.hasPending || len(m.sessions) != len(withNewSession()) {
			t.Fatalf("%s: scans=%d pending=%v sessions=%d", view, *scans, m.hasPending, len(m.sessions))
		}
		if after.row.SourcePath != before.row.SourcePath || m.harness != model.ProviderCodex || m.filterText != "investigat" {
			t.Fatalf("%s: selection or filters changed", view)
		}
		if view == "overview" && m.focus != focusOverview {
			t.Fatal("refresh moved focus")
		}
		if got := ansi.Strip(m.View().Content); strings.Contains(got, "Refreshing") {
			t.Fatalf("%s: status survived completion", view)
		}
		// A finished refresh does not block the next one, and says when
		// nothing changed.
		cmd = pressR(m)
		if cmd == nil {
			t.Fatalf("%s: R after completion did not rescan", view)
		}
		m.Update(cmd())
		if m.notice != "No new sessions or activity." {
			t.Fatalf("%s: unchanged refresh notice = %q", view, m.notice)
		}
	}
}

func TestRefreshKeyAppliesPendingWithoutScanning(t *testing.T) {
	for _, keys := range [][]string{nil, {"enter"}} {
		m, _ := refreshModel(t)
		for _, k := range keys {
			send(m, k)
		}
		m.Update(scanDoneMsg{sessions: withNewSession()})
		if !m.hasPending {
			t.Fatal("expected pending results")
		}
		if pressR(m) != nil || m.hasPending || len(m.sessions) != len(withNewSession()) {
			t.Fatal("R must apply pending results without a rescan")
		}
	}
}

func TestRefreshKeyDuringStartupScan(t *testing.T) {
	m := newModel(context.Background(), dataDeps{rescan: func(context.Context) ([]index.SessionRow, []string, error) {
		return nil, nil, nil
	}}, func() tea.Msg { return nil }, "", "", fixtureSessions())
	m.now = testModel(t).now
	if pressR(m) != nil {
		t.Fatal("R queued a scan while the startup scan was running")
	}
	m.Update(scanDoneMsg{sessions: withNewSession()})
	if m.hasPending || len(m.sessions) != len(withNewSession()) {
		t.Fatal("requested refresh did not apply the startup scan")
	}
	if pressR(m) == nil {
		t.Fatal("R must rescan once the startup scan is done")
	}
}

func TestRefreshWaitsWhileReading(t *testing.T) {
	for _, reading := range []string{"t", "s"} {
		m, _ := refreshModel(t)
		cmd := pressR(m)
		if cmd == nil {
			t.Fatal("R did not start a rescan")
		}
		send(m, reading)
		m.Update(cmd())
		if !m.hasPending || len(m.sessions) != len(fixtureSessions()) {
			t.Fatalf("%s: results reordered the list under a reading view", reading)
		}
	}
}

func TestRefreshAfterSkippedIndexingAsksForScope(t *testing.T) {
	store := &scopeTestStore{}
	m := newModel(context.Background(), dataDeps{settings: store, rescan: func(context.Context) ([]index.SessionRow, []string, error) {
		t.Fatal("unexpected scan")
		return nil, nil, nil
	}}, func() tea.Msg { return nil }, "", "", nil)
	send(m, "esc")
	if pressR(m) != nil || !m.chooseIndexingScope {
		t.Fatal("R must not parse before a scope is chosen")
	}
}
