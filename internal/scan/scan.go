// Package scan discovers native session logs under configured roots,
// applies exclusions, dedupes overlapping roots by canonical path,
// and incrementally indexes new or changed logs. A failing root never
// hides the others, and derived data is pruned only for a confirmed
// full walk or a root removed from the configuration.
package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/agy"
	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

const walkedRootsKey = "walked_roots"

// Stats reports one scan's outcome.
type Stats struct {
	Deferred    int // old, previously unindexed files left for a broader scope
	Discovered  int
	Indexed     int
	Skipped     int // unchanged indexed files or confirmed non-session data
	Partial     int
	Failed      int
	Excluded    int
	Pruned      int      // derived rows removed after confirmed coverage
	FailedRoots []string // roots and names files that could not be read this run
}

// Progress is a runtime snapshot. Discovered grows during the streaming walk.
type Progress struct {
	Phase    string
	Stats    Stats
	Provider model.Provider
	Path     string
}

// Scanner runs discovery plus indexing over configured roots.
type Scanner struct {
	mu       sync.Mutex // serializes scans: interleaved prune passes are unsafe
	Index    *index.Index
	Adapters map[model.Provider]adapter.Adapter
	Config   *config.Config
	// Progress receives running statistics for discovery and indexing.
	// Observer also receives the phase and current source path.
	Progress func(Stats)
	Observer func(Progress)
	// Now supplies a fixed scan-start clock, primarily for deterministic boundary tests.
	Now    func() time.Time
	cutoff time.Time       // protected by mu; fixed for the entire scan
	stale  map[string]bool // protected by mu; unchanged logs to reparse
	// unreadable holds the folders and link targets this scan could
	// not list; nothing under them is deleted. Protected by mu.
	unreadable []string
	summaries  *summaries // protected by mu
}

// superseder is an adapter whose logs can be replaced by another file.
type superseder interface {
	Superseded(path string) (replacement string, ok bool)
	Replaces(path string) (replaced string, ok bool)
}

func (sc *Scanner) indexed(ctx context.Context, path string) (bool, error) {
	_, _, _, _, ok, err := sc.Index.FileState(ctx, path)
	return ok, err
}

// Scan walks every effective root. Roots and folders that cannot be
// read are named in Stats.FailedRoots, and nothing under them is
// pruned. Pruning covers exclusions, confirmed deletions in what was
// listed, and derived data that no configured root reaches any more.
func (sc *Scanner) Scan(ctx context.Context) (Stats, error) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	now := time.Now()
	if sc.Now != nil {
		now = sc.Now()
	}
	sc.cutoff = time.Time{}
	if days, _ := sc.Config.IndexingScope(); days > 0 {
		sc.cutoff = now.Add(-time.Duration(days) * 24 * time.Hour)
	}
	var stats Stats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	sc.observe("discovering", &stats, "", "")
	defer func() { sc.observe("done", &stats, "", "") }()
	seen := map[string]bool{}
	currentRoots := map[string]bool{}
	var walkedRoots []string

	prevRoots, err := sc.storedRoots(ctx)
	if err != nil {
		return stats, err
	}
	prevLinks, err := sc.storedLinks(ctx)
	if err != nil {
		return stats, err
	}
	recorded, err := sc.rootsRecorded(ctx)
	if err != nil {
		return stats, err
	}
	links := linkMap{rootLinks: {}}
	// What a scan that ends early leaves behind for the next one.
	begun, begunLinks := slices.Clone(prevRoots), prevLinks.clone()
	// holdBack is set when an index without root records meets a root
	// that may have led somewhere else.
	holdBack := false
	// The rows as they stood before the walk; it adds only visited ones.
	rows, err := sc.Index.ListSessions(ctx, math.MaxInt32)
	if err != nil {
		return stats, err
	}
	codexAdapter, stale := sc.reloadThreadNames(rows, &stats)
	sc.stale = stale
	if sc.stale == nil {
		sc.stale = map[string]bool{}
	}
	sc.unreadable = nil
	sc.summaries = nil
	roots, err := sc.Roots(ctx, sc.Config)
	if err != nil {
		return stats, err
	}
	if _, ok := sc.Adapters[model.ProviderAgy].(agy.Adapter); ok {
		if sc.summaries, err = sc.newSummaries(ctx, rows, &stats); err != nil {
			return stats, err
		}
		for _, path := range sc.summaries.changed(rows) {
			sc.stale[path] = true
		}
	}
	for _, root := range roots {
		ad, ok := sc.Adapters[root.Provider]
		if !ok {
			sc.unreadable = append(sc.unreadable, config.Canonical(root.Path))
			continue
		}
		switch a := ad.(type) {
		case codex.Adapter:
			ad = codexAdapter
		case agy.Adapter:
			a.Lookup = sc.summaries.load
			ad = a
		}
		rootPath := filepath.Clean(root.Path)
		canonRoot := config.Canonical(rootPath)
		currentRoots[canonRoot] = true
		_, statErr := os.Stat(rootPath)
		broken := statErr != nil
		if target := sc.lastTarget(prevLinks[rootLinks], rootPath, canonRoot, broken); target != rootPath {
			links[rootLinks][rootPath] = target
		}
		if !recorded && broken && len(prevRoots) > 0 && !slices.Contains(prevRoots, canonRoot) && hasBrokenLink(rootPath) {
			holdBack = true
		}
		// Recorded before the walk adds rows, and only when the path
		// resolves, so that a good record is never replaced.
		if !broken {
			if !slices.Contains(begun, canonRoot) {
				begun = append(begun, canonRoot)
				if err := sc.storeRoots(ctx, begun); err != nil {
					return stats, err
				}
			}
			if rootPath != canonRoot && begunLinks[rootLinks][rootPath] != canonRoot {
				begunLinks.add(linkMap{rootLinks: {rootPath: canonRoot}})
				if err := sc.storeLinks(ctx, begunLinks); err != nil {
					return stats, err
				}
			}
		}
		if links[canonRoot] == nil {
			links[canonRoot] = map[string]string{}
		}
		if err := sc.scanRoot(ctx, canonRoot, ad, root.Provider, rows, prevLinks[canonRoot], seen, &stats, links[canonRoot]); err != nil {
			if ctx.Err() != nil {
				return stats, ctx.Err()
			}
			stats.FailedRoots = append(stats.FailedRoots, root.Path)
			sc.unreadable = append(sc.unreadable, canonRoot)
			sc.observe("discovering", &stats, root.Provider, root.Path)
			sc.recordRootStatus(ctx, canonRoot, "unavailable")
			continue
		}
		sc.recordRootStatus(ctx, canonRoot, "ok")
		walkedRoots = append(walkedRoots, canonRoot)
	}

	if err := ctx.Err(); err != nil {
		return stats, err
	}
	sc.observe("finishing", &stats, "", "")

	// What this scan covered: what it listed, and what earlier scans
	// reached through roots and links that may be gone now.
	sc.keepHiddenLinks(links, prevLinks)
	covered := slices.Concat(walkedRoots, links.targets())
	if !holdBack {
		covered = slices.Concat(covered, prevRoots, prevLinks.targets())
	}
	if err := sc.prune(ctx, rows, covered, seen, &stats); err != nil {
		return stats, err
	}
	if holdBack {
		begunLinks.add(links)
		links = begunLinks
	}
	if err := sc.storeLinks(ctx, links); err != nil {
		return stats, err
	}
	if !holdBack {
		if err := sc.Index.SetMeta(ctx, rootsRecordedKey, "1"); err != nil {
			return stats, err
		}
	}
	if sc.summaries != nil {
		if err := sc.storeSummaryDirs(ctx, sc.summaries); err != nil {
			return stats, err
		}
	}

	// Persist roots whose data must survive the next scan: roots
	// walked now, plus previously stored roots still configured but
	// failed this run (their coverage is unconfirmed, not deleted).
	keep := map[string]bool{}
	for _, r := range walkedRoots {
		keep[r] = true
	}
	for _, prev := range prevRoots {
		if currentRoots[prev] || holdBack {
			keep[prev] = true
		}
	}
	if data, err := json.Marshal(stats); err == nil {
		_ = sc.Index.SetMeta(ctx, "last_scan_stats", string(data))
	}
	stored := make([]string, 0, len(keep))
	for r := range keep {
		stored = append(stored, r)
	}
	sort.Strings(stored)
	if err := sc.storeRoots(ctx, stored); err != nil {
		return stats, err
	}
	return stats, nil
}

const rootStatusKey = "root_status"

// LastScanStats returns the persisted stats of the most recent scan.
func (sc *Scanner) LastScanStats(ctx context.Context) (Stats, bool, error) {
	raw, ok, err := sc.Index.GetMeta(ctx, "last_scan_stats")
	if err != nil || !ok || raw == "" {
		return Stats{}, false, err
	}
	var stats Stats
	if err := json.Unmarshal([]byte(raw), &stats); err != nil {
		return Stats{}, false, fmt.Errorf("decode scan stats: %w", err)
	}
	return stats, true, nil
}

// LastScanAt returns the last scan attempt time, if recorded.
func (sc *Scanner) LastScanAt(ctx context.Context) (string, bool, error) {
	return sc.Index.GetMeta(ctx, "last_scan_at")
}

// RootStatus is one root's last scan outcome.
type RootStatus struct {
	State    string `json:"state"` // ok or unavailable
	LastOKAt string `json:"last_ok_at,omitempty"`
	LastTry  string `json:"last_try,omitempty"`
}

// RootStatuses reads the persisted per-root scan status.
func (sc *Scanner) RootStatuses(ctx context.Context) (map[string]RootStatus, error) {
	raw, ok, err := sc.Index.GetMeta(ctx, rootStatusKey)
	if err != nil || !ok || raw == "" {
		return map[string]RootStatus{}, err
	}
	out := map[string]RootStatus{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("decode root status: %w", err)
	}
	return out, nil
}

func (sc *Scanner) recordRootStatus(ctx context.Context, root, state string) {
	statuses, err := sc.RootStatuses(ctx)
	if err != nil {
		statuses = map[string]RootStatus{}
	}
	cur := statuses[root]
	now := time.Now().Format(time.RFC3339)
	cur.State = state
	cur.LastTry = now
	if state == "ok" {
		cur.LastOKAt = now
	}
	statuses[root] = cur
	data, err := json.Marshal(statuses)
	if err != nil {
		return
	}
	_ = sc.Index.SetMeta(ctx, rootStatusKey, string(data))
	_ = sc.Index.SetMeta(ctx, "last_scan_at", now)
	if state == "ok" {
		_ = sc.Index.SetMeta(ctx, "last_scan_ok", now)
	}
}

func (sc *Scanner) storedRoots(ctx context.Context) ([]string, error) {
	raw, ok, err := sc.Index.GetMeta(ctx, walkedRootsKey)
	if err != nil || !ok || raw == "" {
		return nil, err
	}
	var roots []string
	if err := json.Unmarshal([]byte(raw), &roots); err != nil {
		return nil, fmt.Errorf("decode stored roots: %w", err)
	}
	return roots, nil
}

func (sc *Scanner) storeRoots(ctx context.Context, roots []string) error {
	data, err := json.Marshal(roots)
	if err != nil {
		return fmt.Errorf("encode stored roots: %w", err)
	}
	return sc.Index.SetMeta(ctx, walkedRootsKey, string(data))
}

func underAny(path string, roots []string) bool {
	for _, root := range roots {
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// scanRoot walks one canonical root, following symlinked directories
// with a visited set so cycles cannot loop. File and directory
// symlinks resolve to canonical paths, which dedupes overlapping
// roots and symlinked stores. It fails only when the root itself
// cannot be listed; a folder below it is recorded and passed over.
// links collects the links that lead out of the root.
func (sc *Scanner) scanRoot(ctx context.Context, root string, ad adapter.Adapter, provider model.Provider, rows []index.SessionRow, recorded map[string]string, seen map[string]bool, stats *Stats, links map[string]string) error {
	w := &walk{root: root, adapter: ad, provider: provider, rows: rows, recorded: recorded, seen: seen, stats: stats, visited: map[string]bool{}, links: links}
	return sc.walkDir(ctx, w, root)
}

// walk is the state of one root's traversal.
type walk struct {
	root     string
	adapter  adapter.Adapter
	provider model.Provider
	seen     map[string]bool
	stats    *Stats
	visited  map[string]bool
	links    map[string]string
	recorded map[string]string // where this root's links led last time
	rows     []index.SessionRow
}

// hasRows reports whether sessions were indexed under dir.
func (w *walk) hasRows(dir string) bool {
	return slices.ContainsFunc(w.rows, func(row index.SessionRow) bool {
		return underAny(row.SourcePath, []string{dir})
	})
}

// cannotRead records a location whose content is unknown. A location
// that is merely gone is not reported: it may have been deleted during
// the scan, or be a link to a disk that is not mounted.
func (sc *Scanner) cannotRead(stats *Stats, path string, err error) {
	sc.unreadable = append(sc.unreadable, path)
	if !errors.Is(err, fs.ErrNotExist) {
		stats.FailedRoots = append(stats.FailedRoots, path)
	}
}

func (sc *Scanner) walkDir(ctx context.Context, w *walk, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	canonDir := config.Canonical(dir)
	if w.visited[canonDir] {
		return nil
	}
	w.visited[canonDir] = true
	sc.observe("discovering", w.stats, w.provider, canonDir)
	// A failed listing can still return some entries; index those.
	entries, err := os.ReadDir(canonDir)
	if err != nil {
		if canonDir == w.root {
			return err
		}
		sc.cannotRead(w.stats, canonDir, err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(canonDir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			// Still route the file through indexFile so it counts
			// as seen: an unstat-able file must not look deleted.
			if filepath.Ext(entry.Name()) == ".jsonl" {
				if err := sc.indexFile(ctx, path, w.adapter, w.provider, w.seen, w.stats); err != nil {
					return err
				}
			} else {
				w.stats.Failed++
				sc.cannotRead(w.stats, path, err)
			}
			continue
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			resolved := config.Canonical(path)
			target, err := os.Stat(path)
			leads := err != nil || target.IsDir() || filepath.Ext(entry.Name()) == ".jsonl"
			led := sc.lastTarget(w.recorded, path, resolved, err != nil)
			if leads && !underAny(led, []string{w.root}) {
				w.links[path] = led
			}
			if err != nil {
				w.stats.Failed++
				sc.cannotRead(w.stats, resolved, err)
				// A missing folder is named when sessions are behind it.
				if w.hasRows(led) && !slices.Contains(w.stats.FailedRoots, led) {
					w.stats.FailedRoots = append(w.stats.FailedRoots, led)
				}
				continue
			}
			mode = target.Mode()
		}
		if mode.IsDir() {
			if err := sc.walkDir(ctx, w, path); err != nil {
				return err
			}
			continue
		}
		if filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		if err := sc.indexFile(ctx, path, w.adapter, w.provider, w.seen, w.stats); err != nil {
			return err
		}
	}
	return nil
}

func (sc *Scanner) indexFile(ctx context.Context, path string, ad adapter.Adapter, provider model.Provider, seen map[string]bool, stats *Stats) error {
	canon := config.Canonical(path)
	if seen[canon] {
		return nil
	}
	seen[canon] = true
	stats.Discovered++
	sc.observe("indexing", stats, provider, canon)
	defer func() { sc.observe("indexing", stats, provider, canon) }()
	if err := ctx.Err(); err != nil {
		return err
	}

	if sc.Config.Excluded(canon) {
		stats.Excluded++
		return sc.Index.Remove(ctx, canon)
	}
	size, mtimeNanos, cwd, version, wasIndexed, err := sc.Index.FileState(ctx, canon)
	if err != nil {
		return err
	}
	// Remove an excluded row first: the log may turn out unreadable.
	excludedCWD := wasIndexed && cwd != "" && sc.Config.Excluded(cwd)
	if excludedCWD {
		if err := sc.Index.Remove(ctx, canon); err != nil {
			return err
		}
	}
	// Checked before the unchanged-file skip: the log that replaces
	// this one is a different file.
	if s, ok := ad.(superseder); ok {
		if replacement, gone := s.Superseded(canon); gone {
			stats.Skipped++
			// The row stays until the replacement is indexed, so that
			// a scan stopped in between does not lose the conversation.
			if !wasIndexed {
				return nil
			}
			if indexed, err := sc.indexed(ctx, replacement); err != nil || !indexed {
				return err
			}
			stats.Pruned++
			return sc.Index.Remove(ctx, canon)
		}
	}
	info, err := os.Stat(canon)
	if err != nil {
		stats.Failed++
		return nil
	}
	if wasIndexed && size == info.Size() && mtimeNanos == info.ModTime().UnixNano() && version == index.ParserVersion && !sc.stale[canon] {
		if excludedCWD {
			stats.Excluded++
			return nil
		}
		stats.Skipped++
		return nil
	}
	// A log taking over from an indexed one is not new to the index.
	var replaced string
	if r, ok := ad.(superseder); ok {
		if old, yes := r.Replaces(canon); yes {
			indexed, err := sc.indexed(ctx, old)
			if err != nil {
				return err
			}
			if indexed {
				replaced = old
			}
		}
	}
	if !wasIndexed && replaced == "" && !sc.cutoff.IsZero() && info.ModTime().Before(sc.cutoff) {
		stats.Deferred++
		return nil
	}
	// Without its workspace a new conversation could belong to an
	// excluded project, so it waits until the workspace can be read.
	if !wasIndexed && provider == model.ProviderAgy && sc.summaries != nil && sc.summaries.hidesWorkspace(canon) && len(sc.Config.Snapshot().Exclusions) > 0 {
		stats.Failed++
		return nil
	}
	session, err := ad.ParseFile(ctx, canon)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, adapter.ErrNotSession) {
		if err := sc.Index.Remove(ctx, canon); err != nil {
			return err
		}
		if wasIndexed {
			stats.Pruned++
		}
		stats.Skipped++
		return nil
	}
	if err != nil {
		stats.Failed++
		return nil // one bad log must not hide the others
	}
	// Project exclusions match the recorded cwd. The transcript was
	// read only to decide inclusion; nothing of it is indexed.
	if session.CWD != "" && sc.Config.Excluded(session.CWD) {
		stats.Excluded++
		if replaced != "" {
			if err := sc.Index.Remove(ctx, replaced); err != nil {
				return err
			}
		}
		return sc.Index.Remove(ctx, canon)
	}
	session.SourcePath = canon
	for i := range session.Messages {
		session.Messages[i].Locator.SourcePath = canon
	}
	if err := sc.Index.Upsert(ctx, session, info.Size(), info.ModTime()); err != nil {
		return err
	}
	stats.Indexed++
	if session.Partial {
		stats.Partial++
	}
	if replaced != "" {
		stats.Pruned++
		return sc.Index.Remove(ctx, replaced)
	}
	return nil
}

func (sc *Scanner) observe(phase string, stats *Stats, provider model.Provider, path string) {
	snapshot := *stats
	snapshot.FailedRoots = append([]string(nil), stats.FailedRoots...)
	if sc.Observer != nil {
		sc.Observer(Progress{Phase: phase, Stats: snapshot, Provider: provider, Path: path})
	}
	sc.report(&snapshot)
}

func (sc *Scanner) report(stats *Stats) {
	if sc.Progress != nil {
		sc.Progress(*stats)
	}
}

// DefaultAdapters builds the default adapter set. Codex thread names
// and Antigravity summaries are loaded by each scan.
func DefaultAdapters() map[model.Provider]adapter.Adapter {
	return map[model.Provider]adapter.Adapter{
		model.ProviderClaudeCode: claudecode.Adapter{},
		model.ProviderCodex:      codex.Adapter{},
		model.ProviderAgy:        agy.Adapter{},
	}
}
