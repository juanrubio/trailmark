package scan

import (
	"context"
	"math"
)

// prune deletes the rows this scan did not visit that are excluded, or
// that lie under a covered root and outside everything unreadable.
func (sc *Scanner) prune(ctx context.Context, covered []string, seen map[string]bool, stats *Stats) error {
	rows, err := sc.Index.ListSessions(ctx, math.MaxInt32)
	if err != nil {
		return err
	}
	for _, row := range rows {
		path := row.SourcePath
		if seen[path] {
			continue // indexFile has already applied exclusions
		}
		excluded := sc.Config.Excluded(path) || row.CWD != "" && sc.Config.Excluded(row.CWD)
		if !excluded && (!underAny(path, covered) || underAny(path, sc.unreadable)) {
			continue
		}
		if err := sc.Index.Remove(ctx, path); err != nil {
			return err
		}
		if excluded {
			stats.Excluded++
		} else {
			stats.Pruned++
		}
	}
	return nil
}
