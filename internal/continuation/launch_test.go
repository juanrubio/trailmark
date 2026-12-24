package continuation_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

// What is shown and what is started come from one source, so a shell
// must read the shown command as exactly the arguments, directory and
// environment that Trailmark would use.
func TestShellReadsTheCommandAsItsArguments(t *testing.T) {
	base := t.TempDir()
	bin := filepath.Join(base, "bin")
	script := `#!/bin/sh
for a in "$@"; do printf '%s\0' "$a"; done > "$OUT/args"
pwd > "$OUT/dir"
printf '%s' "${CODEX_HOME-unset}" > "$OUT/home"
`
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, id, dir string
		env           continuation.EnvChange
		options       []string
		home          string
	}{
		{"plain", "id-1", "plain", continuation.EnvChange{}, nil, "outer"},
		{"spaces and quotes", `it's "one" two`, `my "proj"'s dir`, continuation.EnvChange{Name: "CODEX_HOME", Value: "/alt home's"}, nil, "/alt home's"},
		{"shell syntax", "$HOME;`id`&&#(x)", "$(touch x);#(y)", continuation.EnvChange{Name: "CODEX_HOME", Value: "$HOME/#(z);"}, []string{"--model", "a b", ""}, "$HOME/#(z);"},
		{"not ASCII", "sesión-日本", "año 日本", continuation.EnvChange{}, []string{"--título=ñ"}, "outer"},
		{"cleared variable", "{cwd}", "-dash", continuation.EnvChange{Name: "CODEX_HOME", Unset: true}, []string{"{id}"}, "unset"},
	} {
		dir := filepath.Join(base, tc.dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := continuation.Prepare(continuation.Request{Action: continuation.Resume, Capability: capCodex, Provider: model.ProviderCodex,
			SessionID: tc.id, CWD: dir, Home: continuation.Home{Env: tc.env, Known: true}, Options: tc.options})
		if !p.Available || p.OpenReason != "" {
			t.Fatalf("%s: %+v", tc.name, p)
		}
		want := append([]string{"codex", "resume", tc.id}, tc.options...)
		if !slices.Equal(p.Args, want) {
			t.Errorf("%s: Args = %q, want %q", tc.name, p.Args, want)
		}
		out := t.TempDir()
		sh := exec.Command("sh", "-c", p.Command)
		sh.Dir = base
		sh.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "OUT=" + out, "CODEX_HOME=outer", "HOME=" + base}
		if msg, err := sh.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", tc.name, err, msg)
		}
		read := func(name string) string {
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		if got := read("args"); got != strings.Join(p.Args[1:], "\x00")+"\x00" {
			t.Errorf("%s: the shell passed %q, want %q", tc.name, got, p.Args[1:])
		}
		if got := strings.TrimSuffix(read("dir"), "\n"); got != p.TargetDir {
			t.Errorf("%s: the shell ran in %q, want %q", tc.name, got, p.TargetDir)
		}
		if got := read("home"); got != tc.home {
			t.Errorf("%s: CODEX_HOME = %q, want %q", tc.name, got, tc.home)
		}
	}
}

func TestOpenReason(t *testing.T) {
	const parts = `The recorded directory contains "." or "..", so Trailmark cannot be sure where the agent would start.`
	const unknown = "Trailmark cannot tell which provider home holds this conversation."
	for _, tc := range []struct {
		action continuation.Action
		cwd    string
		known  bool
		want   string
	}{
		{continuation.Resume, "/work/a/../b", true, parts},
		{continuation.Clean, "/work/./b", true, parts},
		{continuation.Fork, "/work/..", true, parts},
		{continuation.Resume, "work/b", true, "The recorded directory is not an absolute path, so Trailmark cannot be sure where the agent would start."},
		{continuation.Resume, "/work/x", false, unknown},
		{continuation.Fork, "/work/x", false, unknown},
		{continuation.Clean, "/work/x", false, ""},
		{continuation.Resume, "/work/..x/.hidden/a..b", true, ""},
	} {
		p := continuation.Prepare(continuation.Request{Action: tc.action, Capability: capCodex, Provider: model.ProviderCodex, SessionID: "id-1", CWD: tc.cwd, Home: continuation.Home{Known: tc.known}})
		if !p.Available || p.Command == "" || p.OpenReason != tc.want {
			t.Errorf("%s in %s (known %v): available %v, reason %q, want %q", tc.action, tc.cwd, tc.known, p.Available, p.OpenReason, tc.want)
		}
	}
}

func TestHomeKnown(t *testing.T) {
	base := t.TempDir()
	home, alt, archive := filepath.Join(base, "home"), filepath.Join(base, "alt"), filepath.Join(base, "archive")
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", alt)
	const codex, claude, agy = model.ProviderCodex, model.ProviderClaudeCode, model.ProviderAgy
	for _, tc := range []struct {
		name     string
		provider model.Provider
		store    string
		roots    []config.Root
		want     bool
	}{
		{"default", codex, filepath.Join(home, ".codex", "sessions"), nil, true},
		{"environment", claude, filepath.Join(alt, "projects", "-x"), nil, true},
		{"configured root", codex, filepath.Join(archive, "sessions"), []config.Root{{Provider: codex, Path: filepath.Join(archive, "sessions")}}, true},
		{"nested archive", codex, filepath.Join(archive, "me", "sessions"), []config.Root{{Provider: codex, Path: archive}}, false},
		{"no store", codex, "", nil, false},
		{"antigravity default", agy, filepath.Join(home, ".gemini", "antigravity-cli", "brain"), nil, true},
		{"antigravity elsewhere", agy, filepath.Join(archive, "brain"), []config.Root{{Provider: agy, Path: filepath.Join(archive, "brain")}}, false},
	} {
		if got := continuation.HomeEnv(continuation.Resume, tc.provider, tc.store, tc.roots); got.Known != tc.want {
			t.Errorf("%s: %+v, want known %v", tc.name, got, tc.want)
		}
	}
}

func TestOptionsAreAddedToEveryAction(t *testing.T) {
	for action, want := range map[continuation.Action]string{
		continuation.Resume: "codex resume id-1 --model 'big one'",
		continuation.Fork:   "codex fork id-1 --model 'big one'",
		continuation.Clean:  "codex --model 'big one'",
	} {
		r := continuation.Request{Action: action, Capability: capCodex, Provider: model.ProviderCodex, SessionID: "id-1", CWD: "/work/x", Options: []string{"--model", "big one"}}
		if p := continuation.Prepare(r); p.Command != "cd -- /work/x && "+want {
			t.Errorf("%s: %q", action, p.Command)
		}
		r.Options = []string{"--model", "a\x1bb"}
		if p := continuation.Prepare(r); p.Available || p.Command != "" || !strings.Contains(p.Reason, "agent_options") {
			t.Errorf("%s: an option with a control character gave %q, reason %q", action, p.Command, p.Reason)
		}
	}
}
