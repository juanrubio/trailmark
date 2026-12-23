package continuation_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestHomeEnv(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	alt := filepath.Join(base, "alt home's")
	t.Setenv("HOME", home)
	quoted := continuation.ShellQuote(alt)
	def := func(name string) string { return filepath.Join(home, name) }
	cases := []struct {
		name     string
		provider model.Provider
		store    string
		env      string
		want     string
	}{
		{"codex default home", model.ProviderCodex, def(".codex/sessions"), "", ""},
		{"codex other home", model.ProviderCodex, filepath.Join(alt, "sessions"), "", "CODEX_HOME=" + quoted},
		{"codex default home, variable elsewhere", model.ProviderCodex, def(".codex/sessions"), alt, "CODEX_HOME=" + continuation.ShellQuote(def(".codex"))},
		{"codex default home, variable agrees", model.ProviderCodex, def(".codex/sessions"), def(".codex"), ""},
		{"codex other layout", model.ProviderCodex, filepath.Join(base, "backup"), alt, ""},
		{"claude default home", model.ProviderClaudeCode, def(".claude/projects/-work-p"), "", ""},
		{"claude other home", model.ProviderClaudeCode, filepath.Join(alt, "projects", "-work-p"), alt, "CLAUDE_CONFIG_DIR=" + quoted},
		{"claude default home, variable elsewhere", model.ProviderClaudeCode, def(".claude/projects/-work-p"), alt, "CLAUDE_CONFIG_DIR=" + continuation.ShellQuote(def(".claude"))},
		{"claude other layout", model.ProviderClaudeCode, filepath.Join(base, "backup", "-work-p"), alt, ""},
		{"agy", model.ProviderAgy, filepath.Join(alt, "sessions"), alt, ""},
		{"unknown store", model.ProviderCodex, "", alt, ""},
	}
	for _, tc := range cases {
		t.Setenv("CODEX_HOME", "")
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		switch tc.provider {
		case model.ProviderClaudeCode:
			t.Setenv("CLAUDE_CONFIG_DIR", tc.env)
		default:
			t.Setenv("CODEX_HOME", tc.env)
		}
		if got := continuation.HomeEnv(tc.provider, tc.store); got != tc.want {
			t.Errorf("%s: HomeEnv = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestHomeEnvFollowsSymlinkedSessionsDirectory(t *testing.T) {
	base := t.TempDir()
	home, elsewhere := filepath.Join(base, "home"), filepath.Join(base, "disk", "sessions")
	for _, dir := range []string{filepath.Join(home, ".codex"), elsewhere} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(elsewhere, filepath.Join(home, ".codex", "sessions")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	// The scanner records the resolved directory as the store.
	store, err := filepath.EvalSymlinks(elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	if got := continuation.HomeEnv(model.ProviderCodex, store); got != "" {
		t.Errorf("HomeEnv = %q, want the default home recognised", got)
	}
}

func TestPreparePrefixesProviderHome(t *testing.T) {
	for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
		p := continuation.Prepare(action, capCodex, model.ProviderCodex, "id-1", "/work/a && b", "Task", "CODEX_HOME='/alt home'")
		want := map[continuation.Action]string{continuation.Resume: "codex resume id-1", continuation.Fork: "codex fork id-1", continuation.Clean: "codex"}[action]
		if got := "cd -- '/work/a && b' && CODEX_HOME='/alt home' " + want; p.Command != got {
			t.Errorf("%s: command = %q, want %q", action, p.Command, got)
		}
	}
	p := continuation.Prepare(continuation.Resume, capCodex, model.ProviderCodex, "id-1", "/work/x", "Task", "")
	if p.Command != "cd -- /work/x && codex resume id-1" {
		t.Errorf("empty prefix changed the command: %q", p.Command)
	}
}
