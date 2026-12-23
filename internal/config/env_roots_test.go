package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// Default roots follow these variables; tests that need one set it.
func TestMain(m *testing.M) {
	os.Unsetenv("CODEX_HOME")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	os.Exit(m.Run())
}

func TestProviderHomeVariablesAddSessionRoots(t *testing.T) {
	base := t.TempDir()
	home, cfgDir := filepath.Join(base, "home"), filepath.Join(base, "cfg")
	codexHome, claudeHome := filepath.Join(base, "codex-alt"), filepath.Join(base, "claude-alt")
	defaultCodex := filepath.Join(home, ".codex", "sessions")
	for _, dir := range []string{cfgDir, defaultCodex, filepath.Join(codexHome, "sessions"), filepath.Join(claudeHome, "projects")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("TRAILMARK_CONFIG_DIR", cfgDir)
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)

	roots := func() map[config.Root]int {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		out := map[config.Root]int{}
		for _, r := range cfg.EffectiveRoots() {
			out[r]++
		}
		return out
	}
	want := []config.Root{
		{Provider: model.ProviderCodex, Path: defaultCodex},
		{Provider: model.ProviderCodex, Path: filepath.Join(codexHome, "sessions")},
		{Provider: model.ProviderClaudeCode, Path: filepath.Join(claudeHome, "projects")},
	}
	got := roots()
	for _, r := range want {
		if got[r] != 1 {
			t.Errorf("root %+v listed %d times in %+v", r, got[r], got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("roots = %+v, want %d", got, len(want))
	}

	// A variable naming the default home, here through a symlink, adds nothing.
	link := filepath.Join(base, "codex-link")
	if err := os.Symlink(filepath.Join(home, ".codex"), link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", link)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if got := roots(); len(got) != 1 || got[want[0]] != 1 {
		t.Errorf("roots = %+v, want only the default Codex root", got)
	}

	t.Setenv("CODEX_HOME", codexHome)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"disable_default_roots":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := roots(); len(got) != 0 {
		t.Errorf("roots = %+v, want none with defaults disabled", got)
	}
}
