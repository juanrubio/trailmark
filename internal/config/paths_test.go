package config_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
)

func TestLoadExpandsTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := configFile(t, `{
		"roots": [{"provider":"codex","path":"~/logs"}],
		"memory_roots": [{"provider":"codex","path":"~/memories"}],
		"exclusions": ["~/private", "~/other", "/work/abs"]}`)
	cfg := window(t)
	if !cfg.Excluded(filepath.Join(home, "private", "s.jsonl")) {
		t.Errorf("~/ exclusion has no effect: %v", cfg.Exclusions)
	}
	if cfg.Roots[0].Path != filepath.Join(home, "logs") || cfg.MemoryRoots[0].Path != filepath.Join(home, "memories") {
		t.Errorf("roots %v, memory roots %v", cfg.Roots, cfg.MemoryRoots)
	}

	// The file keeps what the user wrote, except for entries changed.
	cfg.Theme = "blue"
	save(t, cfg)
	got := readSaved(t, path)
	if !slices.Equal(got.Exclusions, []string{"~/private", "~/other", "/work/abs"}) || got.Roots[0].Path != "~/logs" {
		t.Errorf("file rewritten: %+v", got)
	}
	cfg.RemoveExclusion(filepath.Join(home, "other"))
	cfg.AddExclusion("/work/new")
	save(t, cfg)
	got = readSaved(t, path)
	if !slices.Equal(got.Exclusions, []string{"~/private", "/work/abs", "/work/new"}) || got.Roots[0].Path != "~/logs" {
		t.Errorf("file: %+v", got)
	}
	if err := cfg.Reload(); err != nil || !cfg.Excluded(filepath.Join(home, "private")) {
		t.Errorf("after reload: %v %v", err, cfg.Exclusions)
	}
}

func TestLoadRejectsPathsThatAreNotAbsolute(t *testing.T) {
	for _, tc := range []struct{ body, field, value string }{
		{`{"exclusions":["private"]}`, "exclusions", `"private"`},
		{`{"exclusions":[""]}`, "exclusions", `""`},
		{`{"exclusions":["~someone/private"]}`, "exclusions", `"~someone/private"`},
		{`{"roots":[{"provider":"codex","path":"./logs"}]}`, "roots", `"./logs"`},
		{`{"memory_roots":[{"provider":"codex","path":"memories"}]}`, "memory_roots", `"memories"`},
	} {
		configFile(t, tc.body)
		_, err := config.Load()
		if err == nil || !strings.Contains(err.Error(), tc.field+":") || !strings.Contains(err.Error(), tc.value) {
			t.Errorf("%s: error %v", tc.body, err)
		}
	}
}
