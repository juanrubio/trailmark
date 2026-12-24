package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
)

func TestCanonicalResolvesAsFarAsThePathExists(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	if err := os.MkdirAll(at("data", "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		"private":  at("data", "private"),
		"dangling": at("unmounted", "logs"),
		"relative": filepath.Join("data", "..", "unmounted", "relative"),
		"chain":    "dangling",
		"loop-a":   "loop-b",
		"loop-b":   "loop-a",
	}
	for name, target := range links {
		if err := os.Symlink(target, at(name)); err != nil {
			t.Fatal(err)
		}
	}
	// ".." in a link target applies to the directory the link reaches,
	// not to the text before it.
	if err := os.Symlink("private/../gone", at("through")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		at("private", "worktree", "deep"): at("data", "private", "worktree", "deep"),
		at("dangling"):                    at("unmounted", "logs"),
		at("dangling", "a", "b"):          at("unmounted", "logs", "a", "b"),
		at("relative", "x"):               at("unmounted", "relative", "x"),
		at("chain", "x"):                  at("unmounted", "logs", "x"),
		at("through", "x"):                at("data", "gone", "x"),
		at("missing", "x"):                at("missing", "x"),
	}
	for path, want := range cases {
		if got := config.Canonical(path); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", path, got, want)
		}
	}
	// A loop cannot be resolved; it must still return.
	if got := config.Canonical(at("loop-a", "x")); got == "" {
		t.Error("loop resolved to nothing")
	}
}

func TestExclusionThroughALinkSurvivesDeletion(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "data", "private")
	if err := os.MkdirAll(filepath.Join(target, "worktree"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "private")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Exclusions: []string{link}}
	cwd := filepath.Join(link, "worktree")
	if !cfg.Excluded(cwd) {
		t.Fatal("not excluded while the directory exists")
	}
	if err := os.RemoveAll(filepath.Join(target, "worktree")); err != nil {
		t.Fatal(err)
	}
	if !cfg.Excluded(cwd) {
		t.Error("deleting the directory lifted the exclusion")
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	if !cfg.Excluded(cwd) {
		t.Error("a dangling link lifted the exclusion")
	}
}
