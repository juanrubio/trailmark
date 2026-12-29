package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/adapter/agy"
	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/clipboard"
	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

// Deps wires the TUI to the Phase 1 index and scanner.
type Deps struct {
	Index   *index.Index
	Scanner *scan.Scanner
	Config  *config.Config
}

// Run loads the cached session list, starts the interactive program,
// and refreshes in the background without blocking the first paint.
func Run(ctx context.Context, deps Deps) error {
	ctx, stop := context.WithCancel(ctx)
	runtime := &scanRuntime{}
	initialCtx, cancelInitial := context.WithCancel(ctx)
	defer cancelInitial()
	previousObserver := deps.Scanner.Observer
	deps.Scanner.Observer = func(p scan.Progress) {
		runtime.setProgress(p)
		if previousObserver != nil {
			previousObserver(p)
		}
	}
	defer func() { runtime.close(stop); deps.Scanner.Observer = previousObserver }()
	load := func(ctx context.Context) ([]index.SessionRow, error) {
		return deps.Index.ListSessions(ctx, 100000)
	}
	sessions, err := load(ctx)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	launchDir, _ := os.Getwd()

	scanAndLoad := func(scanCtx, loadCtx context.Context) ([]index.SessionRow, scan.Stats, error) {
		if !runtime.start() {
			return nil, scan.Stats{}, context.Canceled
		}
		defer runtime.finish()
		stats, scanErr := scanLatest(scanCtx, deps.Config, deps.Scanner)
		fresh, loadErr := load(loadCtx)
		return fresh, stats, errors.Join(scanErr, loadErr)
	}
	rescan := func(rescanCtx context.Context) ([]index.SessionRow, []string, error) {
		child, finish := runtime.rescanContext(rescanCtx)
		defer finish()
		child, cancel := context.WithCancel(child)
		defer cancel()
		detach := context.AfterFunc(ctx, cancel)
		defer detach()
		fresh, stats, err := scanAndLoad(child, ctx)
		return fresh, stats.FailedRoots, err
	}
	reviews, reviewsErr := newSystemReviewer(deps, config.Canonical(home), runtime, func(scanCtx context.Context) ([]index.SessionRow, scan.Stats, error) {
		return scanAndLoad(scanCtx, ctx)
	})
	scanCmd := func() tea.Msg {
		fresh, stats, err := scanAndLoad(initialCtx, ctx)
		if reviewsErr == nil {
			reviews.prune()
		}
		return scanDoneMsg{sessions: fresh, failedRoots: stats.FailedRoots, err: err}
	}
	// loadMemories runs inside the load command, off the update
	// goroutine: all filesystem-bound derivation (root discovery,
	// settings reads, per-session canonicalization) happens here
	// from value snapshots taken on the update goroutine, where
	// Settings mutations also run. It never touches the transcript
	// index, so Memories opens without waiting for a scan —
	// including for its database connection, which the scanner
	// may hold inside a long transaction. Claude project
	// association comes from the session snapshot: a session log's
	// directory is its Claude project directory, mapped to the
	// recorded cwd (first row wins). The adapter's bounded
	// session-log peek covers projects missing from a
	// still-growing snapshot.
	loadMemories := func(loadCtx context.Context, rows []index.SessionRow, cfgSnap *config.Config) (*memory.Catalog, error) {
		byDir := map[string]string{}
		for _, row := range rows {
			if row.Provider != model.ProviderClaudeCode || row.CWD == "" || row.SourcePath == "" {
				continue
			}
			dir := config.Canonical(filepath.Dir(row.SourcePath))
			if _, ok := byDir[dir]; !ok {
				byDir[dir] = row.CWD
			}
		}
		// Exclusions added by another window apply here too.
		if deps.Config != nil && deps.Config.Reload() == nil {
			cfgSnap = deps.Config.Snapshot()
		}
		var excluded func(string) bool
		if cfgSnap != nil {
			excluded = cfgSnap.Excluded
		}
		return memory.Load(loadCtx, memory.Options{
			Roots:              memory.RootsFromConfig(cfgSnap),
			Excluded:           excluded,
			ClaudeProjectByDir: byDir,
		})
	}
	snapshotConfig := func() *config.Config {
		if deps.Config == nil {
			return nil
		}
		return deps.Config.Snapshot()
	}
	d := dataDeps{
		scanProgress:      runtime.progress,
		cancelInitialScan: cancelInitial,
		cancelRescan:      runtime.cancelRescans,
		overview:          deps.Index.Overview,
		page:              deps.Index.TranscriptPage,
		around:            deps.Index.TranscriptAround,
		inSession:         deps.Index.SearchInSession,
		content:           deps.Index.SearchContentRanked,
		marks: func(ctx context.Context, path, query string, from, to int) (map[int]string, error) {
			return deps.Index.MarkMatches(ctx, path, query, from, to, sanitizeText)
		},
		caps: map[model.Provider]model.Capability{
			model.ProviderClaudeCode: claudecode.Adapter{}.Capability(),
			model.ProviderCodex:      codex.Adapter{}.Capability(),
			model.ProviderAgy:        agy.Adapter{}.Capability(),
		},
		copier:         clipboard.System{},
		snapshotConfig: snapshotConfig,
		loadMemories:   loadMemories,
		rescan:         rescan,
		settings:       &settingsBackend{cfg: deps.Config, ix: deps.Index, scanner: deps.Scanner, runtime: runtime},
	}
	if reviewsErr == nil {
		d.reviews = reviews
	}
	// Without it, commands can still be copied.
	if o, err := newSystemOpener(config.Canonical(home)); err == nil {
		d.opener = o
	}
	m := newModel(ctx, d, scanCmd, launchDir, home, sessions)
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithEnvironment(terminalEnvironment(os.Environ())))
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("run TUI: %w", err)
	}
	return nil
}

// scanLatest scans with the settings currently in the file, so that
// another window's changes apply. If the file cannot be read, the
// settings in memory stand.
func scanLatest(ctx context.Context, cfg *config.Config, scanner *scan.Scanner) (scan.Stats, error) {
	if cfg != nil {
		_ = cfg.Reload() // Settings reports a bad file on the next save
	}
	return scanner.Scan(ctx)
}

// settingsBackend adapts config, index, and scanner state to the
// settings view. Changes persist through config.Update.
type settingsBackend struct {
	cfg     *config.Config
	ix      *index.Index
	scanner *scan.Scanner
	runtime *scanRuntime // lets shutdown wait for a running clear
}

func (b *settingsBackend) Roots(ctx context.Context) ([]RootInfo, error) {
	if b.cfg == nil {
		return nil, nil
	}
	statuses, _ := b.scanner.RootStatuses(ctx)
	paths, _ := b.ix.SourcePaths(ctx)
	roots, err := b.scanner.Roots(ctx, b.cfg)
	if err != nil {
		return nil, err
	}
	var out []RootInfo
	for _, r := range roots {
		canon := config.Canonical(r.Path)
		info := RootInfo{
			Provider:   r.Provider,
			Path:       r.Path,
			Configured: b.cfg.IsConfiguredRoot(r.Provider, r.Path),
			State:      "unknown",
		}
		if st, ok := statuses[canon]; ok {
			info.State = st.State
			info.LastOK = st.LastOKAt
		}
		for _, p := range paths {
			if p == canon || strings.HasPrefix(p, canon+string(filepath.Separator)) {
				info.Sessions++
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func (b *settingsBackend) Status(ctx context.Context) (SettingsStatus, error) {
	counts, err := b.ix.Stats(ctx)
	if err != nil {
		return SettingsStatus{}, err
	}
	st := SettingsStatus{Indexed: counts.Sessions, Partial: counts.Partial}
	if stats, ok, err := b.scanner.LastScanStats(ctx); err == nil && ok {
		st.Excluded = stats.Excluded
		st.Deferred = stats.Deferred
	}
	if raw, ok, err := b.ix.GetMeta(ctx, "last_scan_ok"); err == nil && ok && raw != "" {
		st.LastScan = raw
	} else if at, ok, err := b.scanner.LastScanAt(ctx); err == nil && ok {
		st.LastScan = at
	}
	st.IndexPath = b.ix.Path()
	st.DatabaseBytes, st.DatabaseSizeKnown = databaseFileSize(st.IndexPath)
	return st, nil
}

func (b *settingsBackend) Exclusions() []string {
	if b.cfg == nil {
		return nil
	}
	return b.cfg.Snapshot().Exclusions
}

// absolutizePath expands ~ and requires an absolute result, so a
// stored path can never silently re-anchor to a future launch dir.
func absolutizePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	full, err := config.ExpandPath(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(full), nil
}

func (b *settingsBackend) AddRoot(provider model.Provider, path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	if provider != model.ProviderClaudeCode && provider != model.ProviderCodex && provider != model.ProviderAgy {
		return fmt.Errorf("unknown provider %q", provider)
	}
	abs, err := absolutizePath(path)
	if err != nil {
		return err
	}
	return b.cfg.Update(func(draft *config.Config) error {
		draft.AddRoot(config.Root{Provider: provider, Path: abs})
		return nil
	})
}

func (b *settingsBackend) RemoveRoot(_ context.Context, provider model.Provider, path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	// Another window may have removed it already, which is no error.
	listed := b.cfg.IsConfiguredRoot(provider, path)
	return b.cfg.Update(func(draft *config.Config) error {
		if draft.RemoveConfiguredRoot(provider, path) || listed {
			return nil
		}
		for _, d := range config.DefaultRootCandidates() {
			if d.Provider == provider && config.Canonical(d.Path) == config.Canonical(path) {
				draft.DisableDefaultRoots = true
				return nil
			}
		}
		return fmt.Errorf("root not found")
	})
}

// MemoryRoots lists the effective memory roots (derived plus
// configured), including configured roots whose directory is
// currently missing so they stay visible and removable.
func (b *settingsBackend) MemoryRoots() []MemoryRootInfo {
	if b.cfg == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []MemoryRootInfo
	cfg := b.cfg.Snapshot()
	for _, r := range memory.RootsFromConfig(cfg) {
		configured := cfg.IsConfiguredMemoryRoot(r.Provider, r.Path)
		seen[string(r.Provider)+"|"+config.Canonical(r.Path)] = true
		out = append(out, MemoryRootInfo{Provider: r.Provider, Path: r.Path, Configured: configured, Derived: !configured})
	}
	for _, r := range cfg.MemoryRoots {
		key := string(r.Provider) + "|" + config.Canonical(r.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, MemoryRootInfo{Provider: r.Provider, Path: r.Path, Configured: true})
	}
	return out
}

func (b *settingsBackend) AddMemoryRoot(provider model.Provider, path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	if provider != model.ProviderClaudeCode && provider != model.ProviderCodex {
		return fmt.Errorf("unknown provider %q", provider)
	}
	abs, err := absolutizePath(path)
	if err != nil {
		return err
	}
	return b.cfg.Update(func(draft *config.Config) error {
		draft.AddMemoryRoot(config.Root{Provider: provider, Path: abs})
		return nil
	})
}

func (b *settingsBackend) RemoveMemoryRoot(provider model.Provider, path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	listed := b.cfg.IsConfiguredMemoryRoot(provider, path)
	return b.cfg.Update(func(draft *config.Config) error {
		if !draft.RemoveMemoryRoot(provider, path) && !listed {
			return fmt.Errorf("memory root %s is derived, not configured, so it cannot be removed here", path)
		}
		return nil
	})
}

func (b *settingsBackend) AddExclusion(path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	abs, err := absolutizePath(path)
	if err != nil {
		return err
	}
	if err := b.cfg.Update(func(draft *config.Config) error {
		draft.AddExclusion(abs)
		return nil
	}); err != nil {
		return err
	}
	// Applying an exclusion removes already-derived data now; it
	// must not wait for a successful walk that may never come.
	return b.removeExcludedDerived(context.Background())
}

// removeExcludedDerived deletes index rows whose source path or
// recorded cwd falls under any configured exclusion.
func (b *settingsBackend) removeExcludedDerived(ctx context.Context) error {
	paths, err := b.ix.SourcePaths(ctx)
	if err != nil {
		return err
	}
	for _, p := range paths {
		excluded := b.cfg.Excluded(p)
		if !excluded {
			if _, _, cwd, _, ok, err := b.ix.FileState(ctx, p); err == nil && ok && cwd != "" {
				excluded = b.cfg.Excluded(cwd)
			}
		}
		if excluded {
			if err := b.ix.Remove(ctx, p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *settingsBackend) RemoveExclusion(path string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	listed := slices.Contains(b.cfg.Snapshot().Exclusions, path)
	return b.cfg.Update(func(draft *config.Config) error {
		if !draft.RemoveExclusion(path) && !listed {
			return fmt.Errorf("exclusion not found")
		}
		return nil
	})
}

// ClearCache removes the derived data, then compacts the database.
// A confirmed clear completes even if the user quits meanwhile; the
// compaction may be interrupted.
func (b *settingsBackend) ClearCache(ctx context.Context) error {
	if b.runtime != nil {
		if !b.runtime.start() {
			return context.Canceled
		}
		defer b.runtime.finish()
	}
	if err := b.ix.Clear(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	if err := b.ix.Compact(ctx); err != nil {
		return fmt.Errorf("%w: %w", errNotCompacted, err)
	}
	return nil
}

// terminalEnvironment uses conservative xterm rendering for Kitty. Older Kitty
// releases (including 0.16) do not implement REP, but the renderer assumes every
// xterm-kitty terminal does. Ignored REP sequences collapse padding and move
// subsequent panes left. Keep this override local to Bubble Tea; COLORTERM and
// all other environment entries remain available for color/capability detection.
func terminalEnvironment(env []string) []string {
	result := append([]string(nil), env...)
	for i, entry := range result {
		if entry == "TERM=xterm-kitty" {
			result[i] = "TERM=xterm-256color"
		}
	}
	return result
}

func (b *settingsBackend) Theme() string {
	if b.cfg == nil {
		return "green"
	}
	return config.NormalizeTheme(b.cfg.Snapshot().Theme)
}
func (b *settingsBackend) SetTheme(name string) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	return b.cfg.Update(func(draft *config.Config) error {
		draft.Theme = config.NormalizeTheme(name)
		return nil
	})
}

// databaseFileSize includes SQLite's active WAL/shared-memory sidecars without
// checkpointing or otherwise modifying the database. Optional missing files
// contribute zero; any other stat failure leaves the measurement unavailable.
func databaseFileSize(path string) (int64, bool) {
	main, err := os.Stat(path)
	if err != nil || !main.Mode().IsRegular() {
		return 0, false
	}
	total := main.Size()
	for _, suffix := range []string{"-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return 0, false
		}
		total += info.Size()
	}
	return total, true
}

func (b *settingsBackend) IndexingDays() (int, bool) {
	if b.cfg == nil {
		return 0, false
	}
	return b.cfg.IndexingScope()
}
func (b *settingsBackend) SetIndexingDays(days int) error {
	if b.cfg == nil {
		return fmt.Errorf("configuration unavailable")
	}
	return b.cfg.SetIndexingScope(days)
}
