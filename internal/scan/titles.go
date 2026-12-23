package scan

import (
	"context"
	"math"
	"path/filepath"
	"slices"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/model"
)

// reloadThreadNames reads the thread names of every Codex home that
// has a session root and returns the adapter to use for this scan,
// plus the indexed logs whose title no longer matches. Renaming a
// thread changes only the names file, so those logs must be reparsed
// although they are unchanged. A names file that cannot be read is
// listed in stats.FailedRoots, and indexed titles are then kept.
func (sc *Scanner) reloadThreadNames(ctx context.Context, stats *Stats) (adapter.Adapter, map[string]bool, error) {
	ad, ok := sc.Adapters[model.ProviderCodex].(codex.Adapter)
	if !ok {
		return sc.Adapters[model.ProviderCodex], nil, nil
	}
	names := map[string]string{}
	var failed []string
	for _, root := range sc.Config.EffectiveRoots() {
		dir := filepath.Clean(root.Path)
		if root.Provider != model.ProviderCodex || filepath.Base(dir) != "sessions" {
			continue
		}
		path := filepath.Join(filepath.Dir(dir), "session_index.jsonl")
		loaded, err := codex.LoadThreadNames(path)
		if err != nil && !slices.Contains(failed, path) {
			failed = append(failed, path)
		}
		for id, name := range loaded {
			names[id] = name
		}
	}
	rows, err := sc.Index.ListSessions(ctx, math.MaxInt32)
	if err != nil {
		return nil, nil, err
	}
	stale := map[string]bool{}
	for _, row := range rows {
		if row.Provider != model.ProviderCodex {
			continue
		}
		if _, named := names[row.ID]; !named && len(failed) > 0 && row.Title != "" {
			names[row.ID] = row.Title
		}
		if row.Title != names[row.ID] {
			stale[row.SourcePath] = true
		}
	}
	stats.FailedRoots = append(stats.FailedRoots, failed...)
	ad.ThreadNames = names
	return ad, stale, nil
}
