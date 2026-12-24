package scan

import (
	"context"

	"github.com/juanrubio/trailmark/internal/index"
)

// prune deletes the rows, of those indexed before the walk, this scan did not visit that are excluded, or
// whose absence is established: outside everything unreadable, and
// either under a covered location or left over after a scan with no
// failures, when every configured root and link has been listed.
func (sc *Scanner) prune(ctx context.Context, rows []index.SessionRow, covered []string, seen map[string]bool, stats *Stats) error {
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
