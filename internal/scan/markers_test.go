package scan_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// Purpose comes from the adapter and the overview from the index; both
// must skip injected text while the transcript keeps it.
func TestInjectedTextSkippedForPurposeAndLatestExchange(t *testing.T) {
	cases := []struct {
		provider model.Provider
		fixture  string
		want     string
		messages int
	}{
		{model.ProviderCodex, "../adapter/codex/testdata/rollout-markers.jsonl", "<Button> ignores the disabled prop", 5},
		{model.ProviderClaudeCode, "../adapter/claudecode/testdata/markers.jsonl", "<Toast> overlaps the footer", 11},
	}
	for _, tc := range cases {
		t.Run(string(tc.provider), func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			body, err := os.ReadFile(tc.fixture)
			if err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(root, "markers.jsonl")
			if err := os.WriteFile(log, body, 0o600); err != nil {
				t.Fatal(err)
			}
			ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer ix.Close()
			cfg := &config.Config{Roots: []config.Root{{Provider: tc.provider, Path: root}}}
			if _, err := newScanner(ix, cfg).Scan(ctx); err != nil {
				t.Fatal(err)
			}
			rows, err := ix.ListSessions(ctx, 10)
			if err != nil || len(rows) != 1 {
				t.Fatalf("rows = %d, err = %v", len(rows), err)
			}
			if rows[0].Purpose != tc.want {
				t.Errorf("Purpose = %q, want %q", rows[0].Purpose, tc.want)
			}
			ov, err := ix.Overview(ctx, rows[0].SourcePath)
			if err != nil {
				t.Fatal(err)
			}
			if ov.InitialRequest != tc.want || ov.LatestUser != tc.want {
				t.Errorf("InitialRequest = %q, LatestUser = %q, want %q", ov.InitialRequest, ov.LatestUser, tc.want)
			}
			ad := newScanner(ix, cfg).Adapters[tc.provider]
			s, err := ad.ParseFile(ctx, rows[0].SourcePath)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Messages) != tc.messages {
				t.Errorf("transcript messages = %d, want all %d", len(s.Messages), tc.messages)
			}
		})
	}
}
