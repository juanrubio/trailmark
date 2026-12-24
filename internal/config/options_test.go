package config_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestAgentOptions(t *testing.T) {
	path := configFile(t, `{"agent_options": {"claude-code": ["--model", "opus"]}, "theme": "green"}`)
	cfg := window(t)
	snap := cfg.Snapshot()
	if got := snap.AgentOptions[model.ProviderClaudeCode]; !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("options = %q", got)
	}
	snap.AgentOptions[model.ProviderClaudeCode][0] = "changed"
	if got := cfg.Snapshot().AgentOptions[model.ProviderClaudeCode][0]; got != "--model" {
		t.Errorf("a snapshot shares its options with the live settings: %q", got)
	}
	if err := cfg.Update(func(draft *config.Config) error { draft.Theme = "blue"; return nil }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"blue"`) || !strings.Contains(string(data), `"--model"`) {
		t.Errorf("saving the theme lost the options: %s", data)
	}
	// An edit in the file applies without a restart.
	writeConfig(t, path, `{"agent_options": {"codex": ["--search"]}}`)
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Snapshot().AgentOptions; len(got) != 1 || !slices.Equal(got[model.ProviderCodex], []string{"--search"}) {
		t.Errorf("after the edit: %q", got)
	}
}

func TestAgentOptionsRefuseUnknownHarness(t *testing.T) {
	configFile(t, `{"agent_options": {"claude": ["--model"]}}`)
	if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), `"claude"`) || !strings.Contains(err.Error(), "agent_options") {
		t.Errorf("err = %v, want it to name the harness and the setting", err)
	}
}
