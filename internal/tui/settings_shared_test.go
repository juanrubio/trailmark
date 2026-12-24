package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

func TestScanUsesExclusionsAddedByAnotherWindow(t *testing.T) {
	ctx := context.Background()
	t.Setenv("TRAILMARK_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	log := filepath.Join(root, "-work-private", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","sessionId":"s","cwd":"/work/private","message":{"role":"user","content":"synthetic"}}`
	if err := os.WriteFile(log, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := &config.Config{DisableDefaultRoots: true, Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: root}}}
	if err := first.Save(); err != nil {
		t.Fatal(err)
	}
	windows := make([]*config.Config, 2)
	for i := range windows {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		windows[i] = cfg
	}
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	scanner := &scan.Scanner{
		Index:    ix,
		Adapters: map[model.Provider]adapter.Adapter{model.ProviderClaudeCode: claudecode.Adapter{}},
		Config:   windows[0],
	}
	count := func() int {
		t.Helper()
		if _, err := scanLatest(ctx, windows[0], scanner); err != nil {
			t.Fatal(err)
		}
		rows, err := ix.ListSessions(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if n := count(); n != 1 {
		t.Fatalf("indexed %d sessions, want 1", n)
	}

	// Settings changes run beside the scan.
	other := &settingsBackend{cfg: windows[1], ix: ix, scanner: scanner}
	mine := &settingsBackend{cfg: windows[0], ix: ix, scanner: scanner}
	done := make(chan error, 1)
	go func() {
		for _, theme := range []string{"blue", "amber", "monokai", "green"} {
			if err := mine.SetTheme(theme); err != nil {
				done <- err
				return
			}
			// Exclusions are what the scan reads for every file.
			for _, change := range []func(*config.Config){
				func(d *config.Config) { d.AddExclusion("/work/elsewhere") },
				func(d *config.Config) { d.RemoveExclusion("/work/elsewhere") },
			} {
				if err := windows[0].Update(func(d *config.Config) error { change(d); return nil }); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	if n := count(); n != 1 {
		t.Errorf("indexed %d sessions, want 1", n)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if err := other.AddExclusion("/work/private"); err != nil {
		t.Fatal(err)
	}
	// Nothing but the scan itself reads the file in this window.
	if n := count(); n != 0 {
		t.Errorf("%d excluded sessions indexed", n)
	}
	if got := mine.Exclusions(); len(got) != 1 {
		t.Errorf("exclusions shown: %v", got)
	}
}

func TestFailedSaveLeavesSettingsAsTheFileHasThem(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TRAILMARK_CONFIG_DIR", dir)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &settingsBackend{cfg: cfg}
	if b.AddRoot(model.ProviderCodex, "/extra") == nil || b.AddExclusion("/work/x") == nil || b.SetTheme("blue") == nil {
		t.Fatal("an invalid file must be reported")
	}
	if len(cfg.Roots) != 0 || len(b.Exclusions()) != 0 || b.Theme() != "green" {
		t.Errorf("kept unsaved changes: %v %v %s", cfg.Roots, b.Exclusions(), b.Theme())
	}
}
