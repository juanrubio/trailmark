package scan

import (
	"context"
	"math"
)

// prune deletes the rows this scan did not visit that are excluded, or
// whose absence is established: outside everything unreadable, and
// either under a covered location or left over after a scan with no
// failures, when every configured root and link has been listed.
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
		gone := !underAny(path, sc.unreadable) && (len(sc.unreadable) == 0 || underAny(path, covered))
		if !excluded && !gone {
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
