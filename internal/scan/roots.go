package scan

import (
	"context"
	"slices"

	"github.com/juanrubio/trailmark/internal/config"
)

// Roots returns the roots a scan of cfg covers: its effective roots, plus
// default roots scanned before whose folder is no longer detected.
// Those are still configured, so a missing folder is reported and its
// sessions kept. A default folder that never existed is not listed.
func (sc *Scanner) Roots(ctx context.Context, cfg *config.Config) ([]config.Root, error) {
	cfg = cfg.Snapshot() // Settings may change it while this runs
	roots := cfg.EffectiveRoots()
	if cfg.DisableDefaultRoots {
		return roots, nil
	}
	scanned, err := sc.storedRoots(ctx)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, r := range roots {
		listed[string(r.Provider)+"|"+config.Canonical(r.Path)] = true
	}
	for _, r := range config.DefaultRootCandidates() {
		path := config.Canonical(r.Path)
		if slices.Contains(scanned, path) && !listed[string(r.Provider)+"|"+path] {
			roots = append(roots, r)
		}
	}
	return roots, nil
}
