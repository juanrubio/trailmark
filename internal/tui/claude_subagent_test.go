package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

func TestClaudeSubagentsCollapseUnderParent(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "projects")
	project := filepath.Join(root, "-work-sub")
	write := func(path string, sidechain bool) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"type":"user","sessionId":"parent","cwd":"/work/sub","timestamp":"2026-12-20T10:00:00Z","isSidechain":%v,"message":{"role":"user","content":"Synthetic task"}}`+"\n", sidechain)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(project, "parent.jsonl"), false)
	subagents := filepath.Join(project, "parent", "subagents")
	write(filepath.Join(subagents, "agent-a.jsonl"), true)
	write(filepath.Join(subagents, "agent-b.jsonl"), true)
	write(filepath.Join(subagents, "workflows", "run-1", "agent-c.jsonl"), true)

	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	scanner := &scan.Scanner{
		Index:    ix,
		Adapters: map[model.Provider]adapter.Adapter{model.ProviderClaudeCode: claudecode.Adapter{}},
		Config:   &config.Config{DisableDefaultRoots: true, Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: root}}},
	}
	if _, err := scanner.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := ix.ListSessions(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}

	origDirExists := continuation.DirExists
	continuation.DirExists = func(string) bool { return true }
	t.Cleanup(func() { continuation.DirExists = origDirExists })
	m := newModel(ctx, dataDeps{caps: testCaps()}, nil, "", "", rows)
	m.windowDays = 0 // All time

	cards := m.cards()
	if len(cards) != 1 || cards[0].row.ID != "parent" || cards[0].childCount != 3 {
		t.Fatalf("cards = %+v, want one parent with three children", cards)
	}
	send(m, "e")
	if cards = m.cards(); len(cards) != 4 {
		t.Fatalf("expanded cards = %d, want 4", len(cards))
	}

	for i := 1; i < len(cards); i++ {
		m.sel = i
		for _, action := range []continuation.Action{continuation.Resume, continuation.Fork} {
			m.openSheet(action)
			if m.sheet.Available || m.sheet.Command != "" || !strings.Contains(m.sheet.Reason, "parent session") {
				t.Errorf("%s on %s = %+v, want unavailable, pointing at the parent", action, cards[i].row.ID, m.sheet)
			}
		}
		m.openSheet(continuation.Clean)
		if !m.sheet.Available {
			t.Errorf("clean session on %s unavailable: %s", cards[i].row.ID, m.sheet.Reason)
		}
	}
	m.sel = 0
	m.openSheet(continuation.Resume)
	if !m.sheet.Available {
		t.Errorf("parent resume unavailable: %s", m.sheet.Reason)
	}
}

func TestSheetCommandCarriesProviderHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	m := testModel(t)
	m.deps.snapshotConfig = func() *config.Config {
		return &config.Config{Roots: []config.Root{{Provider: model.ProviderCodex, Path: "/alt/sessions"}}}
	}
	store := "/alt/sessions"
	m.sessions = []index.SessionRow{{SourcePath: store + "/a.jsonl", Provider: model.ProviderCodex, ID: "a", CWD: "/work/x", Store: store, LastActivity: at(15, 9)}}
	m.sel = 0
	for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
		m.openSheet(action)
		if m.sheet == nil || !m.sheet.Available {
			t.Fatalf("%s: sheet = %+v", action, m.sheet)
		}
		named := action != continuation.Clean
		if got := strings.Contains(m.sheet.Command, "CODEX_HOME="); got != named {
			t.Errorf("%s: command = %q, variable wanted = %v", action, m.sheet.Command, named)
		}
		view := ansi.Strip(m.viewSheet(200, 40))
		if got := strings.Contains(view, "This command uses the settings, hooks and MCP servers in /alt"); got != named {
			t.Errorf("%s: notice shown = %v, want %v:\n%s", action, got, named, view)
		}
	}
}

func TestSheetRefusesProviderHomeWithControlCharacters(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	m := testModel(t)
	const store = "/alt\x1b[31m/sessions"
	m.deps.snapshotConfig = func() *config.Config {
		return &config.Config{Roots: []config.Root{{Provider: model.ProviderCodex, Path: store}}}
	}
	m.sessions = []index.SessionRow{{SourcePath: "/logs/a.jsonl", Provider: model.ProviderCodex, ID: "a", CWD: "/work/x", Store: store, LastActivity: at(15, 9)}}
	m.sel = 0
	m.openSheet(continuation.Resume)
	if m.sheet == nil || m.sheet.Available || m.sheet.ConfigHome != "" || !strings.Contains(m.sheet.Reason, "provider home") {
		t.Fatalf("sheet = %+v, want the command refused", m.sheet)
	}
}
