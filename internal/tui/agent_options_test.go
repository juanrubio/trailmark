package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestSheetAddsTheConfiguredOptions(t *testing.T) {
	m := testModel(t)
	cfg := &config.Config{AgentOptions: map[model.Provider][]string{model.ProviderCodex: {"--model", "gpt example"}}}
	m.deps.snapshotConfig = func() *config.Config { return cfg.Snapshot() }
	seen := map[model.Provider]bool{}
	for i, c := range m.cards() {
		m.sel = i
		for _, open := range []string{"r", "f", "n"} {
			send(m, open)
			if !m.sheet.Available {
				t.Fatalf("%s: %s", open, m.sheet.Reason)
			}
			want := c.row.Provider == model.ProviderCodex
			if got := strings.HasSuffix(m.sheet.Command, " --model 'gpt example'"); got != want {
				t.Errorf("%s for %s: %q", open, c.row.Provider, m.sheet.Command)
			}
			send(m, "esc")
		}
		seen[c.row.Provider] = true
	}
	if !seen[model.ProviderCodex] || !seen[model.ProviderClaudeCode] {
		t.Fatalf("the fixture must hold both harnesses: %v", seen)
	}
}

func TestSettingsShowActiveOptions(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 120, 40
	m.deps.settings = &fakeSettings{}
	cfg := &config.Config{}
	m.deps.snapshotConfig = func() *config.Config { return cfg.Snapshot() }
	send(m, ",")
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "agent options") {
		t.Errorf("no options are set:\n%s", view)
	}
	cfg.AgentOptions = map[model.Provider][]string{model.ProviderCodex: {"--search"}, model.ProviderClaudeCode: {"--model", "opus"}, model.ProviderAgy: {}}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Extra agent options: Claude Code, Codex") {
		t.Errorf("Settings must show which harnesses have options:\n%s", view)
	}
}
