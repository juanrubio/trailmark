package tui

import (
	"charm.land/lipgloss/v2"
	"context"
	"errors"
	"fmt"
	"github.com/juanrubio/trailmark/internal/scan"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// errNotCompacted marks a clear that removed the data but could not
// return its disk space.
var errNotCompacted = errors.New("could not compact the database")

// cacheClearedMsg reports the end of a clear started from settings.
type cacheClearedMsg struct{ err error }

// clearCacheCmd clears in the background; a large index takes a while.
func (m *appModel) clearCacheCmd() tea.Cmd {
	m.clearing = true
	m.settings.status = "Clearing the cache…"
	store, ctx := m.deps.settings, m.ctx
	return func() tea.Msg { return cacheClearedMsg{store.ClearCache(ctx)} }
}

// finishClear reports the outcome, then rescans.
func (m *appModel) finishClear(err error) tea.Cmd {
	m.clearing = false
	status := "Cache cleared. Rescanning…"
	switch {
	case errors.Is(err, errNotCompacted):
		status = "Cache cleared, but " + err.Error() + ". Rescanning…"
	case err != nil:
		status = "Clear failed: " + err.Error()
	}
	if m.settings == nil {
		m.notice = status
	} else {
		m.settings.status = status
		m.reloadSettings()
	}
	return m.rescanCmd(true)
}

// RootInfo describes one discovery root for the settings view.
type RootInfo struct {
	Provider   model.Provider
	Path       string
	Configured bool
	State      string // ok, unavailable, or unknown
	LastOK     string
	Sessions   int
}

// SettingsStatus summarizes index coverage for the settings view.
type SettingsStatus struct {
	Indexed           int
	Partial           int
	Excluded          int
	Deferred          int
	DatabaseBytes     int64
	DatabaseSizeKnown bool
	IndexPath         string
	LastScan          string
}

// settingsStore is the settings backend the TUI drives. Mutations
// persist configuration and follow the PRD section 8 lifecycle.
type settingsStore interface {
	Roots(ctx context.Context) ([]RootInfo, error)
	Status(ctx context.Context) (SettingsStatus, error)
	Exclusions() []string
	AddRoot(provider model.Provider, path string) error
	RemoveRoot(ctx context.Context, provider model.Provider, path string) error
	AddExclusion(path string) error
	RemoveExclusion(path string) error
	ClearCache(ctx context.Context) error
}

type themeStore interface {
	Theme() string
	SetTheme(name string) error
}

// MemoryRootInfo describes one effective memory root for settings.
type MemoryRootInfo struct {
	Provider   model.Provider
	Path       string
	Configured bool // stored in memory_roots; removable
	Derived    bool // derived from session roots, env, or provider settings
}

// memoryRootsStore is the optional settings capability for memory
// roots, mirroring themeStore: backends without it simply do not
// show the Memory roots section.
type memoryRootsStore interface {
	MemoryRoots() []MemoryRootInfo
	AddMemoryRoot(provider model.Provider, path string) error
	RemoveMemoryRoot(provider model.Provider, path string) error
}

var themeChoices = []struct{ name, label string }{{"green", "Green"}, {"blue", "Blue"}, {"amber", "Amber"}, {"monokai", "Monokai"}}

func themeLabel(name string) string {
	for _, choice := range themeChoices {
		if choice.name == config.NormalizeTheme(name) {
			return choice.label
		}
	}
	return "Green"
}

type settingsItem struct {
	kind      string // root, memory-root, section, exclusion, action
	label     string
	root      RootInfo
	memRoot   MemoryRootInfo
	exclusion string
	action    string // add-root, add-memory-root, add-exclusion, clear-cache, rescan
}

type settingsState struct {
	items       []settingsItem
	cursor      int
	mode        string // list, input, confirm, theme
	themeCursor int
	scopeCursor int
	inputKind   string // root or exclusion
	input       string
	provider    model.Provider
	confirm     string
	// confirmScroll is the first confirmation line shown.
	confirmScroll int
	noRescan      bool // confirm applies without a session rescan (memory roots)
	onConfirm     func() string
	clearCache    bool // the pending confirmation clears the cache
	status        string
	roots         []RootInfo
	settings      SettingsStatus
}

func (m *appModel) openSettings() {
	st := &settingsState{mode: "list", provider: model.ProviderClaudeCode}
	m.settings = st
	m.reloadSettings()
}

func (m *appModel) reloadSettings() {
	st := m.settings
	if st == nil || m.deps.settings == nil {
		return
	}
	roots, err := m.deps.settings.Roots(m.ctx)
	if err == nil {
		st.roots = roots
	}
	status, err := m.deps.settings.Status(m.ctx)
	if err == nil {
		st.settings = status
	}
	st.items = nil
	st.items = append(st.items, settingsItem{kind: "action", label: "Rescan now", action: "rescan"}, settingsItem{kind: "action", label: "Theme: " + themeLabel(m.themeName), action: "theme"})
	if _, ok := m.deps.settings.(indexingScopeStore); ok {
		st.items = append(st.items, settingsItem{kind: "action", label: "Indexing scope: " + indexingScopeLabel(m.indexingDays()), action: "indexing-scope"})
	}
	for _, r := range roots {
		label := providerLabel(r.Provider) + "  " + r.Path
		if r.Configured {
			label += "  (configured)"
		}
		if r.State != "" {
			label += "  [" + r.State + "]"
		}
		st.items = append(st.items, settingsItem{kind: "root", label: label, root: r})
	}
	st.items = append(st.items, settingsItem{kind: "action", label: "Add root…", action: "add-root"})
	if store, ok := m.deps.settings.(memoryRootsStore); ok {
		st.items = append(st.items, settingsItem{kind: "section", label: "Memory roots"})
		for _, r := range store.MemoryRoots() {
			label := providerLabel(r.Provider) + "  " + r.Path
			switch {
			case r.Configured:
				label += "  (configured)"
			case r.Derived:
				label += "  (derived)"
			}
			st.items = append(st.items, settingsItem{kind: "memory-root", label: label, memRoot: r})
		}
		st.items = append(st.items, settingsItem{kind: "action", label: "Add memory root…", action: "add-memory-root"})
	}
	for _, ex := range m.deps.settings.Exclusions() {
		st.items = append(st.items, settingsItem{kind: "exclusion", label: ex, exclusion: ex})
	}
	st.items = append(st.items,
		settingsItem{kind: "action", label: "Add exclusion…", action: "add-exclusion"},
		settingsItem{kind: "action", label: "Clear cache…", action: "clear-cache"})
	if st.cursor >= len(st.items) {
		st.cursor = len(st.items) - 1
	}
	if st.cursor < 0 {
		st.cursor = 0
	}
}

func (m *appModel) onSettingsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	st := m.settings
	s := msg.String()
	// While clearing, settings can be read and left, not changed.
	if m.clearing {
		switch s {
		case "esc", "q", "j", "down", "k", "up":
		default:
			return m, nil
		}
	}
	switch st.mode {
	case "indexing-scope":
		return m.onIndexingScopeKey(s, false)
	case "theme":
		switch s {
		case "esc", "q":
			st.mode = "list"
			st.status = ""
		case "j", "down":
			st.themeCursor = min(len(themeChoices)-1, st.themeCursor+1)
		case "k", "up":
			st.themeCursor = max(0, st.themeCursor-1)
		case "enter":
			store, ok := m.deps.settings.(themeStore)
			if !ok {
				st.status = "Could not save theme: configuration unavailable"
				break
			}
			name := themeChoices[st.themeCursor].name
			if err := store.SetTheme(name); err != nil {
				st.status = "Could not save theme: " + err.Error()
				break
			}
			m.themeName = name
			st.mode = "list"
			st.status = "Theme saved: " + themeLabel(name)
			m.reloadSettings()
		}
		return m, nil
	case "input":
		switch s {
		case "esc":
			st.mode = "list"
			st.input = ""
		case "enter":
			return m, m.finishSettingsInput()
		case "backspace":
			runes := []rune(st.input)
			if len(runes) > 0 {
				st.input = string(runes[:len(runes)-1])
			}
		case "tab":
			if st.inputKind == "memory-root" {
				if st.provider == model.ProviderClaudeCode {
					st.provider = model.ProviderCodex
				} else {
					st.provider = model.ProviderClaudeCode
				}
			} else {
				switch st.provider {
				case model.ProviderClaudeCode:
					st.provider = model.ProviderCodex
				case model.ProviderCodex:
					st.provider = model.ProviderAgy
				default:
					st.provider = model.ProviderClaudeCode
				}
			}
		default:
			if msg.Text != "" {
				st.input += msg.Text
			}
		}
		return m, nil
	case "confirm":
		switch s {
		case "j", "down", "k", "up", "pgdown", "pgup":
			m.scrollConfirm(s)
		case "y", "enter":
			st.confirmScroll = 0
			if st.clearCache {
				st.clearCache = false
				st.mode = "list"
				return m, m.clearCacheCmd()
			}
			msgText := ""
			if st.onConfirm != nil {
				msgText = st.onConfirm()
			}
			st.mode = "list"
			st.onConfirm = nil
			st.status = msgText
			m.reloadSettings()
			if st.noRescan {
				st.noRescan = false
				return m, nil
			}
			return m, m.rescanCmd(true)
		case "esc", "n", "q":
			st.mode = "list"
			st.confirmScroll = 0
			st.onConfirm = nil
			st.noRescan = false
			st.clearCache = false
		}
		return m, nil
	}
	switch s {
	case "esc", "q":
		m.settings = nil
	case "j", "down":
		if st.cursor < len(st.items)-1 {
			st.cursor++
		}
	case "k", "up":
		if st.cursor > 0 {
			st.cursor--
		}
	case "a":
		st.mode = "input"
		st.inputKind = "root"
		st.input = ""
	case "x":
		st.mode = "input"
		st.inputKind = "exclusion"
		st.input = ""
	case "d":
		m.confirmDeleteSettingsItem()
	case "R":
		return m, m.rescanCmd(true)
	case "enter":
		if st.cursor >= 0 && st.cursor < len(st.items) {
			switch st.items[st.cursor].action {
			case "indexing-scope":
				st.mode = "indexing-scope"
				st.status = ""
				for i, days := range indexingChoices {
					if days == m.indexingDays() {
						st.scopeCursor = i
					}
				}
			case "theme":
				st.mode = "theme"
				st.status = ""
				for i, choice := range themeChoices {
					if choice.name == config.NormalizeTheme(m.themeName) {
						st.themeCursor = i
						break
					}
				}
			case "rescan":
				return m, m.rescanCmd(true)
			case "add-root":
				st.mode = "input"
				st.inputKind = "root"
				st.input = ""
			case "add-memory-root":
				st.mode = "input"
				st.inputKind = "memory-root"
				st.input = ""
				if st.provider == model.ProviderAgy {
					st.provider = model.ProviderClaudeCode
				}
			case "add-exclusion":
				st.mode = "input"
				st.inputKind = "exclusion"
				st.input = ""
			case "clear-cache":
				st.confirm = "Clearing removes Trailmark's derived index, snippets, and search data. Configuration and exclusions are kept, and source logs are never deleted. The next scan rebuilds the index from sources that remain included."
				st.clearCache = true
				st.mode = "confirm"
			}
		}
	}
	return m, nil
}

func (m *appModel) confirmDeleteSettingsItem() {
	st := m.settings
	if m.deps.settings == nil || st.cursor < 0 || st.cursor >= len(st.items) {
		return
	}
	item := st.items[st.cursor]
	switch item.kind {
	case "root":
		if item.root.Configured {
			st.confirm = fmt.Sprintf("Remove the configured root %s? Its derived index data is removed unless the same source remains included through another root. Source logs are not deleted.", item.root.Path)
		} else {
			st.confirm = fmt.Sprintf("This is a detected default root (%s). Removing it disables all default roots; configured roots remain. Its derived data is removed unless included through another root. Source logs are not deleted.", item.root.Path)
		}
		provider, path := item.root.Provider, item.root.Path
		st.onConfirm = func() string {
			if err := m.deps.settings.RemoveRoot(m.ctxProvider(), provider, path); err != nil {
				return "Remove failed: " + err.Error()
			}
			return "Root removed. Rescanning…"
		}
		st.mode = "confirm"
	case "memory-root":
		store, ok := m.deps.settings.(memoryRootsStore)
		if !ok {
			return
		}
		if !item.memRoot.Configured {
			st.status = "Derived memory roots are not stored in memory_roots and cannot be removed here. They come from session roots, CLAUDE_CONFIG_DIR/CODEX_HOME, or Claude's autoMemoryDirectory; change that source or add an exclusion for the path."
			return
		}
		st.confirm = fmt.Sprintf("Remove the configured memory root %s? It stops being read as an extra memory root (a derived root for the same path, if any, still applies). Memory files are never modified or deleted.", item.memRoot.Path)
		provider, path := item.memRoot.Provider, item.memRoot.Path
		st.noRescan = true
		st.onConfirm = func() string {
			if err := store.RemoveMemoryRoot(provider, path); err != nil {
				return "Remove failed: " + err.Error()
			}
			return "Memory root removed. Press R in Memories to refresh."
		}
		st.mode = "confirm"
	case "exclusion":
		st.confirm = fmt.Sprintf("Remove the exclusion %s? Matching sources will be indexed again on the next scan.", item.exclusion)
		path := item.exclusion
		st.onConfirm = func() string {
			if err := m.deps.settings.RemoveExclusion(path); err != nil {
				return "Remove failed: " + err.Error()
			}
			return "Exclusion removed. Rescanning…"
		}
		st.mode = "confirm"
	}
}

func (m *appModel) ctxProvider() context.Context { return m.ctx }

func (m *appModel) finishSettingsInput() tea.Cmd {
	st := m.settings
	value := strings.TrimSpace(st.input)
	st.mode = "list"
	st.input = ""
	if value == "" {
		st.status = "Nothing entered."
		return nil
	}
	if st.inputKind == "exclusion" {
		// Exclusions are destructive to derived data: explain and
		// confirm before applying, like root removal and clearing.
		st.confirm = fmt.Sprintf("Apply the exclusion %s? Matching sessions' derived text, snippets, and search results are removed from the index immediately and on every scan. Source logs are not deleted.", value)
		st.onConfirm = func() string {
			if err := m.deps.settings.AddExclusion(value); err != nil {
				return "Failed: " + err.Error()
			}
			return "Exclusion applied; matching derived data removed. Rescanning…"
		}
		st.mode = "confirm"
		return nil
	}
	if st.inputKind == "memory-root" {
		store, ok := m.deps.settings.(memoryRootsStore)
		if !ok {
			st.status = "Failed: memory roots are unavailable in this configuration"
			return nil
		}
		if err := store.AddMemoryRoot(st.provider, value); err != nil {
			st.status = "Failed: " + err.Error()
			return nil
		}
		st.status = "Memory root added. Press R in Memories to refresh."
		m.reloadSettings()
		return nil
	}
	if err := m.deps.settings.AddRoot(st.provider, value); err != nil {
		st.status = "Failed: " + err.Error()
		return nil
	}
	st.status = "Root added. Rescanning…"
	m.reloadSettings()
	return m.rescanCmd(true)
}

// rescanCmd runs a background rescan; apply makes the result replace
// the visible list immediately (settings-triggered), preserving the
// selected session where it still exists.
func (m *appModel) rescanCmd(apply bool) tea.Cmd {
	if m.deps.rescan == nil {
		return nil
	}
	// An empty index with no saved scope must not parse unasked.
	if store, ok := m.deps.settings.(indexingScopeStore); ok && len(m.sessions) == 0 {
		if _, set := store.IndexingDays(); !set {
			m.chooseIndexingScope, m.scopeCursor = true, 1
			m.settings = nil
			return nil
		}
	}
	m.applyNextScan = apply
	m.scanSeq++
	m.scansRunning++
	id := m.scanSeq
	if apply {
		m.applyScanID = id
	}
	rescan := m.deps.rescan
	ctx := m.ctx
	cmd := func() tea.Msg {
		sessions, failed, err := rescan(ctx)
		return scanDoneMsg{id: id, sessions: sessions, failedRoots: failed, err: err}
	}
	if len(m.sessions) == 0 {
		m.initialIndexing = true
		m.initialScanID = id
		m.initialCanceling = false
		m.initialFrame = 0
		m.initialStarted = m.now()
		m.initialProgress = scan.Progress{}
		m.settings = nil
		return tea.Batch(cmd, m.initialTick())
	}
	return cmd
}

// viewSettings renders the sources/settings view.
func (m *appModel) viewSettings(w, h int) string {
	st := m.settings
	if st.mode == "indexing-scope" {
		return m.viewIndexingScope(w, h, false)
	}
	// Said for as long as it lasts, also after leaving and returning.
	said := st.status
	if m.clearing {
		said = "Clearing the cache…"
	}
	if st.mode == "theme" {
		lines := []string{m.styles().heading.Render("Theme"), "", m.styles().path.Render("Current: " + themeLabel(m.themeName)), ""}
		for i, choice := range themeChoices {
			label := choice.label
			if choice.name == config.NormalizeTheme(m.themeName) {
				label += " (current)"
			}
			row := "  " + label
			if i == st.themeCursor {
				row = m.paintBackground(m.styles().selected.Width(w).Render(m.styles().accent.Render(m.selectionMarker())+label), true)
			}
			lines = append(lines, row)
		}
		if said != "" {
			lines = append(lines, "", m.styles().gold.Render(oneLine(said)))
		}
		footer := m.rule(w) + "\n" + m.shortcutHints("  ", "↑↓/jk", "Select", "Enter", "Save", "Esc", "Cancel")
		return fitPane(strings.Join(lines, "\n"), w, max(1, h-lipgloss.Height(footer))) + "\n" + footer
	}

	if st.mode == "confirm" {
		return m.viewConfirm(w, h)
	}

	lines := []string{m.styles().heading.Render("Sources and settings"), ""}
	unavailable := 0
	for _, r := range st.roots {
		if r.State == "unavailable" {
			unavailable++
		}
	}
	lines = append(lines, m.styles().muted.Render(fmt.Sprintf("Older unindexed files deferred (last scan): %d", st.settings.Deferred)))
	lines = append(lines, fmt.Sprintf("Indexed: %s · Partial: %d · Unavailable roots: %d · Excluded (last scan): %d", sessionCount(st.settings.Indexed), st.settings.Partial, unavailable, st.settings.Excluded))
	if st.settings.LastScan != "" {
		lines = append(lines, "Last successful scan: "+oneLine(st.settings.LastScan))
	}
	if st.settings.IndexPath != "" {
		lines = append(lines, "Index: "+oneLine(st.settings.IndexPath))
	}
	var extra []string
	for _, p := range []model.Provider{model.ProviderClaudeCode, model.ProviderCodex, model.ProviderAgy} {
		if len(m.agentOptions()[p]) > 0 {
			extra = append(extra, providerLabel(p))
		}
	}
	if len(extra) > 0 {
		lines = append(lines, "Extra agent options: "+strings.Join(extra, ", "))
	}
	size := "Unavailable"
	if st.settings.DatabaseSizeKnown {
		size = formatDatabaseSize(st.settings.DatabaseBytes)
	}
	lines = append(lines, wrap(m.styles().path.Render("Database size: "+size), w)...)
	lines = append(lines, "", m.styles().heading.Render("Roots and actions"))
	cursorLine := 0
	for i, item := range st.items {
		marker := "  "
		if i == st.cursor {
			marker = m.styles().accent.Render(m.selectionMarker())
			cursorLine = len(lines)
		}
		prefix := ""
		label := item.label
		switch item.kind {
		case "root":
			prefix = "Root: "
			label += " · " + sessionCount(item.root.Sessions)
			if item.root.LastOK != "" {
				label += " · last ok " + item.root.LastOK
			}
		case "memory-root":
			prefix = "Memory root: "
		case "exclusion":
			prefix = "Exclusion: "
		}
		label = oneLine(label)
		row := marker + truncate(prefix+label, w-2)
		if item.kind == "section" {
			row = marker + m.styles().heading.Render(truncate(label, w-2))
		}
		if item.kind == "root" || item.kind == "memory-root" || item.kind == "exclusion" {
			row = marker + m.styles().path.Render(truncate(prefix+label, w-2))
		}
		if i == st.cursor {
			row = m.paintBackground(m.styles().selected.Width(w).Render(row), true)
		}
		lines = append(lines, row)
	}
	// Status, errors and the path being typed sit above the key hints,
	// outside the footer's notice limit.
	var block []string
	if said != "" {
		block = wrap(oneLine(said), w)
	}
	keys := []string{"↑↓/jk", "Select", "a", "Add root", "x", "Add exclusion", "d", "Remove", "R", "Rescan", "Esc", "Back"}
	if st.mode == "input" {
		label := "Exclusion path:"
		switch st.inputKind {
		case "root":
			label = "Root path (" + providerLabel(st.provider) + ", Tab switches provider):"
		case "memory-root":
			label = "Memory root path (" + providerLabel(st.provider) + ", Tab switches provider):"
		}
		block = append(block, wrap(label, w)...)
		block = append(block, inputTail(oneLine(st.input), w))
		keys = []string{"Enter", "Save", "Esc", "Cancel"}
	}
	hints := m.hintLines(w, keys...)
	// Leave the list at least one line, keeping the block's end.
	if room := max(1, h-len(hints)-2); len(block) > room {
		block = block[len(block)-room:]
	}
	footer := strings.Join(append(append([]string{m.rule(w)}, block...), hints...), "\n")
	bodyH := max(1, h-lipgloss.Height(footer))
	return fitPane(windowLines(lines, cursorLine, bodyH), w, bodyH) + "\n" + footer
}

// viewConfirm shows a whole confirmation, scrolling when it is taller
// than the view.
func (m *appModel) viewConfirm(w, h int) string {
	st := m.settings
	lines := append([]string{m.styles().heading.Render("Confirm"), ""}, wrap(oneLine(st.confirm), w)...)
	keys := []string{"y/Enter", "Confirm", "Esc/n", "Cancel"}
	if len(lines)+1+len(m.hintLines(w, keys...)) > h {
		keys = append(keys, "↑↓/jk", "Scroll")
	}
	hints := m.hintLines(w, keys...)
	bodyH := max(1, h-1-len(hints))
	st.confirmScroll = scrollStart(len(lines), st.confirmScroll, bodyH)
	body := fitPane(strings.Join(lines[st.confirmScroll:], "\n"), w, bodyH)
	return body + "\n" + m.rule(w) + "\n" + strings.Join(hints, "\n")
}

// scrollConfirm moves the confirmation from where it is shown.
func (m *appModel) scrollConfirm(key string) {
	w, h, _, _ := m.viewport()
	m.viewConfirm(w, h)
	step := 1
	if key == "pgdown" || key == "pgup" {
		step = max(1, h/2)
	}
	if key == "k" || key == "up" || key == "pgup" {
		step = -step
	}
	m.settings.confirmScroll += step
	m.viewConfirm(w, h)
}

// inputTail is the end of a typed value and its cursor, cut at the
// front to fit w cells.
func inputTail(value string, w int) string {
	s := value + "_"
	if lipgloss.Width(s) <= w {
		return s
	}
	runes := []rune(s)
	runes = runes[max(0, len(runes)-w):]
	for len(runes) > 1 && lipgloss.Width("…"+string(runes)) > w {
		runes = runes[1:]
	}
	return "…" + string(runes)
}

func formatDatabaseSize(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	value := float64(bytes)
	for _, unit := range []string{"KiB", "MiB", "GiB"} {
		value /= 1024
		if value < 1024 || unit == "GiB" {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return "Unavailable"
}
