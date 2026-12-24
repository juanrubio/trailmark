package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/scan"
)

func TestSettingsListsAndRemovesAMissingDefaultRoot(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("TRAILMARK_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(base, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	backend := func() (*settingsBackend, []RootInfo) {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		b := &settingsBackend{cfg: cfg, ix: ix, scanner: &scan.Scanner{Index: ix, Config: cfg, Adapters: scan.DefaultAdapters(home)}}
		if _, err := b.scanner.Scan(ctx); err != nil {
			t.Fatal(err)
		}
		roots, err := b.Roots(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return b, roots
	}
	backend()
	if err := os.RemoveAll(filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	b, roots := backend()
	if len(roots) != 1 || roots[0].State != "unavailable" || roots[0].Configured {
		t.Fatalf("roots = %+v, want the missing default listed as unavailable", roots)
	}
	if err := b.RemoveRoot(ctx, roots[0].Provider, roots[0].Path); err != nil {
		t.Fatal(err)
	}
	if _, roots := backend(); len(roots) != 0 {
		t.Errorf("roots after removal = %+v", roots)
	}
}
