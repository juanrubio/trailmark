package scan

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/juanrubio/trailmark/internal/config"
)

// Roots returns the roots a scan of cfg covers: its effective roots, plus
// default roots scanned before whose folder is no longer detected. A
// linked one is recognized by the record of its path.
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
	links, err := sc.storedLinks(ctx)
	if err != nil {
		return nil, err
	}
	recorded, err := sc.rootsRecorded(ctx)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, r := range roots {
		listed[string(r.Provider)+"|"+config.Canonical(r.Path)] = true
	}
	for _, r := range config.DefaultRootCandidates() {
		path := config.Canonical(r.Path)
		_, linked := links[rootLinks][filepath.Clean(r.Path)]
		// Without records, a broken link may be a root scanned before.
		unrecorded := !recorded && len(scanned) > 0 && hasBrokenLink(r.Path)
		if (linked || unrecorded || slices.Contains(scanned, path)) && !listed[string(r.Provider)+"|"+path] {
			roots = append(roots, r)
		}
	}
	return roots, nil
}
