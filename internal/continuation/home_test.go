package continuation_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestHomeEnv(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	alt := filepath.Join(base, "alt home's")
	archive := filepath.Join(base, "archive")
	t.Setenv("HOME", home)
	quoted := "CODEX_HOME=" + continuation.ShellQuote(alt)
	claudeQuoted := "CLAUDE_CONFIG_DIR=" + continuation.ShellQuote(alt)
	def := func(name string) string { return filepath.Join(home, name) }
	root := func(p model.Provider, path string) []config.Root { return []config.Root{{Provider: p, Path: path}} }
	const codex, claude = model.ProviderCodex, model.ProviderClaudeCode
	altSessions := filepath.Join(alt, "sessions")
	altProject := filepath.Join(alt, "projects", "-work-p")
	cases := []struct {
		name     string
		provider model.Provider
		store    string
		env      string
		roots    []config.Root
		want     string // Resume and Fork
		rootHome string
		clean    string
	}{
		{"codex default home", codex, def(".codex/sessions"), "", nil, "", "", ""},
		{"codex environment home", codex, altSessions, alt, nil, quoted, "", quoted},
		{"codex default home, variable elsewhere", codex, def(".codex/sessions"), alt, nil, "CODEX_HOME=" + continuation.ShellQuote(def(".codex")), "", "CODEX_HOME=" + continuation.ShellQuote(def(".codex"))},
		{"codex default home, variable agrees", codex, def(".codex/sessions"), def(".codex"), nil, "", "", ""},
		{"codex configured root", codex, altSessions, "", root(codex, altSessions), quoted, alt, ""},
		{"codex unconfigured home", codex, altSessions, "", nil, "", "", ""},
		{"codex nested under a broad root", codex, filepath.Join(archive, "someone", "sessions"), "", root(codex, archive), "", "", ""},
		{"codex nested under a sessions root", codex, filepath.Join(archive, "sessions", "bob", "sessions"), "", root(codex, filepath.Join(archive, "sessions")), "", "", ""},
		{"codex root for another provider", codex, altSessions, "", root(claude, altSessions), "", "", ""},
		{"claude default home", claude, def(".claude/projects/-work-p"), "", nil, "", "", ""},
		{"claude environment home", claude, altProject, alt, nil, claudeQuoted, "", claudeQuoted},
		{"claude default home, variable elsewhere", claude, def(".claude/projects/-work-p"), alt, nil, "env -u CLAUDE_CONFIG_DIR", "", "env -u CLAUDE_CONFIG_DIR"},
		{"claude default home, variable agrees", claude, def(".claude/projects/-work-p"), def(".claude"), nil, "", "", ""},
		{"claude configured root", claude, altProject, "", root(claude, filepath.Join(alt, "projects")), claudeQuoted, alt, ""},
		{"claude nested under a broad root", claude, filepath.Join(archive, "x", "projects", "-work-p"), "", root(claude, archive), "", "", ""},
		{"agy", model.ProviderAgy, altSessions, alt, root(model.ProviderAgy, altSessions), "", "", ""},
		{"unknown store", codex, "", alt, nil, "", "", ""},
	}
	for _, tc := range cases {
		t.Setenv("CODEX_HOME", "")
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		if tc.provider == claude {
			t.Setenv("CLAUDE_CONFIG_DIR", tc.env)
		} else {
			t.Setenv("CODEX_HOME", tc.env)
		}
		for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
			want, wantRoot := tc.want, tc.rootHome
			if action == continuation.Clean {
				want, wantRoot = tc.clean, ""
			}
			got := continuation.HomeEnv(action, tc.provider, tc.store, tc.roots)
			if got.Env.Shell() != want || got.ConfigHome != wantRoot {
				t.Errorf("%s (%s): HomeEnv = %q, %q, want %q, %q", tc.name, action, got.Env.Shell(), got.ConfigHome, want, wantRoot)
			}
		}
	}
}

func TestHomeEnvComparesResolvedPaths(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	disk := filepath.Join(base, "disk", "sessions")
	real := filepath.Join(base, "real-codex")
	link := filepath.Join(base, "linked codex")
	for _, dir := range []string{filepath.Join(home, ".codex"), disk, filepath.Join(real, "sessions")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for target, name := range map[string]string{disk: filepath.Join(home, ".codex", "sessions"), real: link} {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	// The scanner records resolved directories as stores.
	resolved := func(path string) string {
		out, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	t.Setenv("CODEX_HOME", "")
	if got := continuation.HomeEnv(continuation.Resume, model.ProviderCodex, resolved(disk), nil); got.Env.Shell() != "" || !got.Known {
		t.Errorf("default home: HomeEnv = %+v, want nothing to set", got)
	}
	t.Setenv("CODEX_HOME", link)
	store := resolved(filepath.Join(real, "sessions"))
	want := "CODEX_HOME=" + continuation.ShellQuote(link)
	if got := continuation.HomeEnv(continuation.Resume, model.ProviderCodex, store, nil); got.Env.Shell() != want || got.ConfigHome != "" {
		t.Errorf("environment home: HomeEnv = %+v, want %q", got, want)
	}
}

func TestPreparePrefixesProviderHome(t *testing.T) {
	for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
		p := prepare(action, capCodex, model.ProviderCodex, "id-1", "/work/a && b", continuation.EnvChange{Name: "CODEX_HOME", Value: "/alt home"})
		want := map[continuation.Action]string{continuation.Resume: "codex resume id-1", continuation.Fork: "codex fork id-1", continuation.Clean: "codex"}[action]
		if got := "cd -- '/work/a && b' && CODEX_HOME='/alt home' " + want; p.Command != got {
			t.Errorf("%s: command = %q, want %q", action, p.Command, got)
		}
	}
	p := prepare(continuation.Resume, capCodex, model.ProviderCodex, "id-1", "/work/x", continuation.EnvChange{})
	if p.Command != "cd -- /work/x && codex resume id-1" {
		t.Errorf("empty prefix changed the command: %q", p.Command)
	}
}

func TestPrepareClearsClaudeVariableForTheDefaultHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capClaude := model.Capability{Provider: model.ProviderClaudeCode, ResumeTemplate: "claude --resume {id}", CleanTemplate: "claude"}
	known := continuation.HomeEnv(continuation.Resume, model.ProviderClaudeCode, filepath.Join(home, ".claude", "projects", "-work-x"), nil)
	p := prepare(continuation.Resume, capClaude, model.ProviderClaudeCode, "id-1", "/work/x", known.Env)
	if want := "cd -- /work/x && env -u CLAUDE_CONFIG_DIR claude --resume id-1"; p.Command != want {
		t.Errorf("command = %q, want %q", p.Command, want)
	}
}
