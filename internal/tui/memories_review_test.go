package tui

// Regression tests for reviewer findings: stale refresh results and
// one-shot search-match reveal.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestMemoriesStaleRefreshResultDiscarded(t *testing.T) {
	m, loader := memTestModel(t)
	openMemoriesForTest(t, m)
	original := m.mem.catalog

	// A result from an older generation must not replace the catalog.
	m.Update(memoriesLoadedMsg{gen: m.mem.loadGen - 1, catalog: &memory.Catalog{}})
	if m.mem.catalog != original {
		t.Fatal("stale load result replaced the current catalog")
	}

	// The latest generation still applies.
	_, cmd := m.Update(key("R"))
	if cmd == nil {
		t.Fatal("R must start a refresh load")
	}
	fresh := &memory.Catalog{}
	loader.cat = fresh
	m.Update(cmd())
	if m.mem.catalog != fresh {
		t.Fatal("latest load result was not applied")
	}
}

func TestMemoriesProjectPathSanitizedEverywhere(t *testing.T) {
	m, loader := memTestModel(t)
	evil := "/fake/\x1b[31mevil\x1b]8;;https://example.invalid\x07proj"
	loader.cat = &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-evil", DocumentID: "d-evil", Path: "/fake/memory/evil.md",
		Provider: model.ProviderCodex, Category: memory.CategoryNote,
		Title: "Fictional evil-path note", StartLine: 1, EndLine: 2,
		Text: "Body.", RawText: "Body.", ModTime: time.Now(),
		ProjectCWD: evil, ProjectEvidence: "rollout-header",
	}}}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	openMemoriesForTest(t, m)
	content := m.View().Content
	if strings.Contains(content, "\x1b]8") || strings.Contains(content, "[31mevil") {
		t.Error("recorded project path reached the terminal unsanitized (list or detail)")
	}
	send(m, "p")
	content = m.View().Content
	if strings.Contains(content, "\x1b]8") || strings.Contains(content, "[31mevil") {
		t.Error("recorded project path reached the terminal unsanitized (project selector)")
	}
	m.Update(key("esc"))
	// Scope header after choosing the evil cwd.
	chooseOption(t, m, "p", evil)
	content = m.View().Content
	if strings.Contains(content, "\x1b]8") || strings.Contains(content, "[31mevil") {
		t.Error("recorded project path reached the terminal unsanitized (scope header)")
	}
}

func TestMemoriesRenderedEntitiesCannotInjectControls(t *testing.T) {
	m, loader := memTestModel(t)
	text := "Before &#x1b;[8mhiddenword&#x1b;[0m after, plus &#27; decimal and &#27[8mnosemi&#27[0m semicolon-less and &#x10000001b;[8moverflow&#x10000001b;[0m wrapped and ~~&#x**1b**;[8msplitentity~~ split."
	loader.cat = &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-ent", DocumentID: "d-ent", Path: "/fake/memory/ent.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Entity sample", StartLine: 1, EndLine: 1,
		Text: text, RawText: text, ModTime: time.Now(), ProjectEvidence: "unknown",
	}}}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	openMemoriesForTest(t, m)
	content := m.View().Content
	if strings.Contains(content, "\x1b[8m") {
		t.Error("entity-decoded conceal sequence reached the terminal")
	}
	// The word remains readable as ordinary text.
	if joined := ansi.Strip(strings.Join(noteLines(m, loader.cat.Entries[0], 200), "")); !strings.Contains(joined, "&#x1b;[8mhiddenword") {
		t.Errorf("the reference must be shown as it is written: %q", joined)
	}
}

func TestMemoriesSourcesPathsSanitized(t *testing.T) {
	m, loader := memTestModel(t)
	evil := "/fake/\x1b[31mred\x1b]8;;https://example.invalid\x07path"
	loader.cat.Documents = append(loader.cat.Documents, memory.Document{
		ID: "d-evil", Path: evil + "/bad.md", Provider: model.ProviderCodex,
		Category: memory.CategoryNote, Status: "unreadable", StatusDetail: "fictional",
	})
	loader.cat.Sources = append(loader.cat.Sources, memory.SourceStatus{
		Provider: model.ProviderCodex, Root: evil, State: "unreadable",
	})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	openMemoriesForTest(t, m)
	send(m, "i")
	content := m.View().Content
	if strings.Contains(content, "\x1b]8") || strings.Contains(content, "[31mred") {
		t.Error("source or document path reached the sources view unsanitized")
	}
}

func TestMemoriesCurrentProjectIncludesNested(t *testing.T) {
	m, loader := memTestModel(t)
	// Session scope: Current project rooted at the fixture repo.
	m.project = "current"
	base := config.Canonical(t.TempDir())
	root := filepath.Join(base, "repos", "atlas")
	mkdirs(t, filepath.Join(root, "sub", "dir"), root+"-other")
	m.projectRoot = root
	m.projectRootSet = true
	loader.cat.Entries = append(loader.cat.Entries, memory.Entry{
		ID: "e-nested", DocumentID: "d-nested", Path: "/fake/projects/atlas/memory/nested.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Nested dir note", StartLine: 1, EndLine: 1, Text: "x", RawText: "x",
		ModTime: time.Now(), ProjectCWD: filepath.Join(root, "sub", "dir"), ProjectEvidence: "session-association",
	})
	openMemoriesForTest(t, m)
	if m.mem.scope != "current" {
		t.Fatal("carried Current project scope must keep containment matching")
	}
	found := false
	for _, e := range m.mem.visibleEntries() {
		if e.ID == "e-nested" {
			found = true
		}
	}
	if !found {
		t.Error("memory recorded in a repo subdirectory vanished from Current project scope")
	}
	if got := m.mem.projectScopeLabel(); got != "Current project" {
		t.Errorf("scope label = %q, want Current project", got)
	}
}

func TestMemoriesCurrentProjectExcludesParents(t *testing.T) {
	m, loader := memTestModel(t)
	m.project = "current"
	base := config.Canonical(t.TempDir())
	root := filepath.Join(base, "repos", "atlas")
	mkdirs(t, filepath.Join(root, "sub", "dir"), root+"-other")
	m.projectRoot = root
	m.projectRootSet = true
	for _, cwd := range []string{filepath.Dir(root), base, root + "-other"} {
		loader.cat.Entries = append(loader.cat.Entries, memory.Entry{
			ID: cwd, DocumentID: cwd, Path: "/fake/parent.md",
			Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
			Title: "Outside " + cwd, StartLine: 1, EndLine: 1, Text: "x", RawText: "x",
			ProjectCWD: cwd, ProjectEvidence: "session-association",
		})
	}
	openMemoriesForTest(t, m)
	for _, e := range m.mem.visibleEntries() {
		if strings.HasPrefix(e.Title, "Outside ") {
			t.Errorf("Current project includes a memory recorded in %s", e.ProjectCWD)
		}
	}
}

func TestMemoriesReferenceChooserReachesLaterRefs(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	selectMemoryForTest(t, m, "e-note") // note ref + origin session b1
	send(m, "o")
	if m.overlay != overlaySelector {
		t.Fatal("chooser must open")
	}
	// Second option is the origin session; choosing it must be
	// reachable despite the resolved note listed first.
	send(m, "j")
	send(m, "enter")
	if m.memoriesOpen() {
		t.Fatal("choosing the session reference must close Memories")
	}
	c, ok := m.selected()
	if !ok || c.row.ID != "b1" {
		t.Fatalf("selected session = %v, want b1", c.row.ID)
	}
}

func TestMemoriesSearchQueryNormalizedAcrossRefresh(t *testing.T) {
	m, loader := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "migration ")
	send(m, "enter")
	before := len(m.mem.matches)
	if before == 0 {
		t.Fatal("trailing-space query must match initially")
	}
	_, cmd := m.Update(key("R"))
	if cmd == nil {
		t.Fatal("R must refresh")
	}
	m.Update(cmd())
	if len(m.mem.matches) != before {
		t.Fatalf("matches changed across refresh: before=%d after=%d (loader calls %d)", before, len(m.mem.matches), loader.calls)
	}
	// Category changes recompute with the same normalized query.
	send(m, "a")
	if len(m.mem.matches) == 0 {
		t.Error("matches vanished after category change")
	}
}

func TestMemoriesReferenceOpensHiddenTarget(t *testing.T) {
	m, loader := memTestModel(t)
	now := time.Now()
	loader.cat = &memory.Catalog{Entries: []memory.Entry{
		{
			ID: "e-src", DocumentID: "d-src", Path: "/fake/memories/MEMORY.md",
			Provider: model.ProviderCodex, Category: memory.CategoryConsolidated,
			Title: "Consolidated source", StartLine: 1, EndLine: 2, Text: "x", RawText: "x",
			ModTime: now, ProjectEvidence: "unknown",
			References: []memory.Reference{{Raw: "rollout_summaries/hidden.md", Kind: "note", EntryID: "e-hidden", Status: "resolved"}},
		},
		{
			ID: "e-hidden", DocumentID: "d-hidden", Path: "/fake/memories/rollout_summaries/hidden.md",
			Provider: model.ProviderCodex, Category: memory.CategorySupporting,
			Title: "Hidden supporting target", StartLine: 1, EndLine: 2, Text: "y", RawText: "y",
			ModTime: now, ProjectEvidence: "rollout-header",
		},
	}}
	openMemoriesForTest(t, m)
	// Default categories hide the supporting target.
	for _, e := range m.mem.visibleEntries() {
		if e.ID == "e-hidden" {
			t.Fatal("precondition: supporting target must start hidden")
		}
	}
	send(m, "o")
	e, ok := m.mem.selectedEntry()
	if !ok || e.ID != "e-hidden" {
		t.Fatalf("selected = %v, want hidden target opened via broadened scope", e.ID)
	}
	if m.mem.catIdx != 1 {
		t.Errorf("categories must broaden to All, catIdx=%d", m.mem.catIdx)
	}
}

func TestMemoriesOpenDuringInitialIndexing(t *testing.T) {
	m, _ := memTestModel(t)
	m.initialIndexing = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	_, cmd := m.Update(key("m"))
	if cmd == nil {
		t.Fatal("m during initial indexing must start the memory load")
	}
	m.Update(cmd())
	if !m.memoriesOpen() || m.mem.catalog == nil {
		t.Fatal("Memories must open without waiting for indexing")
	}
	if view := m.View().Content; !strings.Contains(view, "Memories") {
		t.Error("Memories must render over the indexing screen")
	}
	if !m.initialIndexing {
		t.Error("opening Memories must not disturb the running indexing")
	}
	// Esc from the memories list returns to the indexing screen.
	send(m, "esc")
	if m.memoriesOpen() {
		t.Fatal("Esc must leave Memories")
	}
	if view := m.View().Content; strings.Contains(view, "Notes and consolidated") {
		t.Error("indexing screen must render again after leaving Memories")
	}
}

func TestHelpScrollableAtShortHeight(t *testing.T) {
	m, _ := memTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	send(m, "?")
	first := m.View().Content
	if strings.Contains(first, "Memory sources and coverage") {
		t.Skip("help fits without scrolling at this size")
	}
	for range 30 {
		send(m, "j")
	}
	scrolled := m.View().Content
	if !strings.Contains(scrolled, "Memory sources and coverage") {
		t.Error("Memories help section must be reachable by scrolling at 80x24")
	}
	for range 30 {
		send(m, "k")
	}
	if back := m.View().Content; !strings.Contains(back, "Move selection") {
		t.Error("scrolling back up must return to the top of help")
	}
}

func TestMemoriesLoadUsesSessionSnapshotNotDatabase(t *testing.T) {
	m, loader := memTestModel(t)
	openMemoriesForTest(t, m)
	if len(loader.snapshot) != len(m.sessions) || len(loader.snapshot) == 0 {
		t.Fatalf("loader must receive the in-memory session snapshot (%d rows), got %d", len(m.sessions), len(loader.snapshot))
	}
	for i := range loader.snapshot {
		if loader.snapshot[i].SourcePath != m.sessions[i].SourcePath {
			t.Fatalf("snapshot row %d mismatch", i)
		}
	}
}

func TestMemoriesTextCannotBecomeControls(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	const hidden = "&#x1b;[8mhidden&#27;[0m"
	for _, text := range []string{
		"```sh\nrun --a && run --b " + hidden + "\n```",
		"<pre>\n\n```\n" + hidden + "\n```\n</pre>",
		"    ~~~\n\n" + hidden,
		"- item\n\n    " + hidden,
		"[x](a" + hidden + " trailing",
		"Paragraph\n    " + hidden,
		"[ok][r]\n\n](x" + hidden + ")\n\n[r]: https://example.invalid",
		"~~<https://example.invalid/" + hidden + ">~~",
		"~~[x](https://example.invalid/?a=" + hidden + ")~~",
		"`<https://example.invalid/" + hidden + ">` then <https://example.invalid/" + hidden + ">",
		"[x](https://example.invalid/" + hidden + ")",
		"![x](https://example.invalid/ \"" + hidden + "\")",
		"|a|\n|-|\n|" + hidden + "|",
		"# " + hidden,
	} {
		for _, keep := range []bool{false, true} {
			m.ascii = keep
			painted := strings.Join(noteLines(m, memory.Entry{ID: text, Text: text, RawText: text}, 200), "\n")
			if strings.Contains(painted, "\x1b[8m") {
				t.Errorf("%q hides text: %q", text, painted)
			}
			if shown := ansi.Strip(painted); !strings.Contains(shown, hidden) {
				t.Errorf("%q does not show the reference as it is written:\n%s", text, shown)
			}
		}
	}
	m.ascii = false
	text := "a && b, fish & chips &amp; `x &amp; y`"
	if got := ansi.Strip(strings.Join(noteLines(m, memory.Entry{ID: "amp", Text: text}, 80), "\n")); got != "a && b, fish & chips & x &amp; y" {
		t.Errorf("ampersands: %q", got)
	}
}

func TestMemoriesSearchCancelAfterRefreshRestoresResults(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "migration")
	send(m, "enter")
	committed := len(m.mem.matches)
	if committed == 0 {
		t.Fatal("precondition: committed search must have matches")
	}
	// Start a refresh, then begin editing a different query.
	_, cmd := m.Update(key("R"))
	if cmd == nil {
		t.Fatal("R must refresh")
	}
	send(m, "s")
	typeText(m, "zzzznope")
	// Refresh lands mid-edit and recomputes with the draft.
	m.Update(cmd())
	// Cancel restores the committed query AND its results.
	send(m, "esc")
	if m.mem.searchQuery != "migration" {
		t.Fatalf("query = %q, want restored migration", m.mem.searchQuery)
	}
	if len(m.mem.matches) != committed {
		t.Fatalf("matches = %d, want restored %d", len(m.mem.matches), committed)
	}
}

func TestSettingsOpensFromMemoriesAndReturns(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, ",")
	if m.settings == nil {
		t.Fatal(", in Memories must open Settings")
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Sources and settings") {
		t.Fatal("Settings must render above Memories")
	}
	// Keys go to Settings while it is open (j moves its cursor,
	// not the memory selection).
	selBefore := m.mem.sel
	send(m, "j")
	if m.mem.sel != selBefore {
		t.Fatal("keys leaked to Memories while Settings was open")
	}
	send(m, "esc")
	if m.settings != nil {
		t.Fatal("Esc must close Settings")
	}
	if !m.memoriesOpen() {
		t.Fatal("closing Settings must return to Memories")
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Memories") {
		t.Fatal("Memories must render again after Settings closes")
	}
	// Also from the Sources screen.
	send(m, "i")
	send(m, ",")
	if m.settings == nil {
		t.Fatal(", in Memory Sources must open Settings")
	}
	send(m, "esc")
	if m.settings != nil || !m.memoriesOpen() {
		t.Fatal("closing Settings from Sources must return to Memories")
	}
}

func TestCommaTypesInMemoriesFilter(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "/")
	send(m, ",")
	if m.settings != nil {
		t.Fatal(", while editing the filter must not open Settings")
	}
	if m.mem.filterText != "," {
		t.Fatalf("filter text = %q, want the typed comma", m.mem.filterText)
	}
}

func TestModeStylingDistinctAndShortcutInStatusBars(t *testing.T) {
	m, _ := memTestModel(t)
	m.noColor = false
	m.theme = nil
	// Sessions status bar advertises m.
	footer := ansi.Strip(m.renderFooter(140))
	if !strings.Contains(footer, "m Memories") {
		t.Errorf("session status bar must show the m shortcut: %q", footer)
	}
	sessionHeader := m.renderHeader(140)
	openMemoriesForTest(t, m)
	memHeader := m.memHeader(140)
	if sessionHeader == memHeader {
		t.Fatal("mode headers must differ")
	}
	// Memories header uses the inverted accent badge style (accent
	// background), unlike the Sessions accent wordmark.
	if got := m.styles().modeBadge.GetBackground(); got != lipgloss.Color(m.palette().accent) {
		t.Errorf("mode badge background = %v, want accent %v", got, m.palette().accent)
	}
	if m.styles().modeBadge.GetBackground() == m.styles().heading.GetBackground() {
		t.Error("mode badge must differ from the heading style")
	}
	if !strings.Contains(ansi.Strip(memHeader), "Memories") {
		t.Error("memories header must name the mode")
	}
	// Memories status bar advertises m back to Sessions.
	memFooter := ansi.Strip(m.memFooter(140))
	if !strings.Contains(memFooter, "m Sessions") {
		t.Errorf("memories status bar must show the m shortcut: %q", memFooter)
	}
}

func TestMemoriesMatchRevealOnlyOnce(t *testing.T) {
	m, loader := memTestModel(t)
	var body strings.Builder
	body.WriteString("# Long fictional note\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&body, "Filler line %d about fictional systems.\n", i)
		if i == 45 {
			body.WriteString("The needleword appears here.\n")
		}
	}
	text := body.String()
	loader.cat = &memory.Catalog{Entries: []memory.Entry{{
		ID: "e-long", DocumentID: "d-long", Path: "/fake/memory/long.md",
		Provider: model.ProviderClaudeCode, Category: memory.CategoryNote,
		Title: "Long fictional note", StartLine: 1, EndLine: 62,
		Text: text, RawText: text, ModTime: time.Now(), ProjectEvidence: "unknown",
	}}}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	openMemoriesForTest(t, m)
	send(m, "s")
	typeText(m, "needleword")
	send(m, "enter")
	send(m, "n")
	if m.mem.activeLine == 0 {
		t.Fatal("match navigation must set the active line")
	}
	_ = m.View()
	if m.mem.detailScroll == 0 {
		t.Fatal("first render must reveal the match below the fold")
	}
	if m.mem.revealPending {
		t.Fatal("reveal must be consumed after the first render")
	}
	// Manual scrolling back to the top must stick.
	for range 10 {
		send(m, "pgup")
	}
	_ = m.View()
	if m.mem.detailScroll != 0 {
		t.Fatalf("manual scroll snapped back to the match: detailScroll=%d", m.mem.detailScroll)
	}
}
