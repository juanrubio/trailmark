package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

type clearingSettings struct {
	fakeSettings
	calls int
	err   error
}

func (c *clearingSettings) ClearCache(context.Context) error {
	c.calls++
	return c.err
}

// confirmClear opens settings, picks Clear cache and confirms it,
// returning the command the confirmation produced.
func confirmClear(t *testing.T, m *appModel) tea.Cmd {
	t.Helper()
	send(m, ",")
	for i, item := range m.settings.items {
		if item.action == "clear-cache" {
			m.settings.cursor = i
		}
	}
	send(m, "enter")
	return press(m, "y")
}

func TestClearingTheCacheRunsOutsideTheUpdateLoop(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want []string
		not  string
	}{
		{"success", nil, []string{"Cache cleared. Rescanning…"}, "failed"},
		{"clear failed", errors.New("disk says no"), []string{"Clear failed: disk says no"}, "Cache cleared"},
		{"compaction failed", fmt.Errorf("%w: disk full", errNotCompacted), []string{"Cache cleared, but", "disk full"}, "Clear failed"},
	} {
		store := &clearingSettings{err: tc.err}
		rescans := 0
		m := testModel(t)
		m.deps.settings = store
		m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) {
			rescans++
			return nil, nil, nil
		}
		cmd := confirmClear(t, m)
		if store.calls != 0 || cmd == nil {
			t.Fatalf("%s: clearing must be a command: %d calls, cmd nil %v", tc.name, store.calls, cmd == nil)
		}
		if !strings.Contains(m.settings.status, "Clearing") {
			t.Errorf("%s: status while clearing = %q", tc.name, m.settings.status)
		}
		_, rescan := m.Update(cmd())
		for _, want := range tc.want {
			if !strings.Contains(m.settings.status, want) {
				t.Errorf("%s: status %q lacks %q", tc.name, m.settings.status, want)
			}
		}
		if strings.Contains(m.settings.status, tc.not) {
			t.Errorf("%s: status %q must not say %q", tc.name, m.settings.status, tc.not)
		}
		if rescan == nil {
			t.Fatalf("%s: no rescan after clearing", tc.name)
		}
		rescan()
		if rescans != 1 {
			t.Errorf("%s: rescans = %d", tc.name, rescans)
		}
	}
}

func TestSettingsRefusesChangesWhileClearing(t *testing.T) {
	store := &clearingSettings{err: errors.New("boom")}
	m := testModel(t)
	m.deps.settings = store
	cmd := confirmClear(t, m)
	if cmd == nil {
		t.Fatal("clearing must be a command")
	}
	for _, k := range []string{"enter", "a", "x", "d", "R"} {
		if got := press(m, k); got != nil || m.settings.mode != "list" {
			t.Fatalf("%s acted while clearing: mode %q", k, m.settings.mode)
		}
	}
	press(m, "esc")
	if m.settings != nil {
		t.Fatal("Esc must still leave settings")
	}
	m.Update(cmd())
	if !strings.Contains(m.notice, "Clear failed: boom") {
		t.Errorf("a failure after leaving settings must be shown, notice = %q", m.notice)
	}
}

func TestSettingsSizeDropsAfterClearing(t *testing.T) {
	ctx := context.Background()
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	s := &model.Session{Provider: model.ProviderCodex, ID: "a", SourcePath: "/logs/a", Store: "/logs",
		Messages: []model.Message{{Seq: 1, Role: "user", Kind: "message", Text: strings.Repeat("synthetic filler ", 100000)}}}
	if err := ix.Upsert(ctx, s, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	backend := &settingsBackend{cfg: &config.Config{}, ix: ix, scanner: &scan.Scanner{Index: ix}}
	before, err := backend.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.ClearCache(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := backend.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Indexed != 0 || after.DatabaseBytes >= before.DatabaseBytes/4 {
		t.Fatalf("size %d -> %d, %d sessions", before.DatabaseBytes, after.DatabaseBytes, after.Indexed)
	}
}
