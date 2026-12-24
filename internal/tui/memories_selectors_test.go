package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

// currentOption names the option marked as current, and says whether
// the cursor is on it.
func currentOption(m *appModel) (name string, selected bool) {
	for i, o := range m.selectorOptions() {
		if o.note == "current" {
			return o.name, i == m.selCursor
		}
	}
	return "", false
}

// chooseOption opens the selector behind a key and applies the option
// whose label or name is want.
func chooseOption(t *testing.T, m *appModel, openKey, want string) {
	t.Helper()
	send(m, openKey)
	if m.overlay != overlaySelector {
		t.Fatalf("%s must open a selector", openKey)
	}
	for i, o := range m.selectorOptions() {
		if o.label == want || o.name == want {
			m.selCursor = i
			send(m, "enter")
			if m.overlay != overlayNone {
				t.Fatalf("Enter on %q must close the selector", want)
			}
			return
		}
	}
	t.Fatalf("no option %q in %q", want, optionLabels(m))
}

func TestMemoriesProjectSelectorListsProjectsWithCounts(t *testing.T) {
	m, _ := memTestModel(t)
	m.width, m.height = 120, 40
	openMemoriesForTest(t, m)
	send(m, "p")
	if got := strings.Join(optionLabels(m), "|"); got != "All projects|Current project|/home/dev/repos/atlas|/home/dev/repos/infra|Unknown/global" {
		t.Fatalf("options = %s", got)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"All projects (current)", "6 memories", "atlas", "3 memories", "infra", "1 memory", "Unknown/global", "2 memories", "Type to filter:"} {
		if !strings.Contains(view, want) {
			t.Errorf("selector misses %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "session") {
		t.Errorf("counts must be memories, not sessions:\n%s", view)
	}
	typeKeys(m, "infr")
	if got := strings.Join(optionLabels(m), "|"); got != "/home/dev/repos/infra" {
		t.Fatalf("typed filter lists %s", got)
	}
	m.Update(key("enter"))
	if m.overlay != overlayNone || m.mem.project != "/home/dev/repos/infra" || m.mem.projectScopeLabel() != "infra" {
		t.Fatalf("chose %q (%q)", m.mem.project, m.mem.projectScopeLabel())
	}
	if m.project != "" || m.manualProject {
		t.Error("choosing in Memories must not change the session scope")
	}
}

func TestMemoriesProjectSelectorEscKeepsTheScope(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	chooseOption(t, m, "p", "/home/dev/repos/atlas")
	send(m, "j")
	send(m, "p")
	if label, on := currentOption(m); label != "atlas" || !on {
		t.Errorf("preselected %q (cursor on it: %v), want atlas", label, on)
	}
	m.Update(key("down"))
	m.Update(tea.PasteMsg{Content: "unknown"})
	m.Update(key("esc"))
	m.Update(key("esc"))
	if m.overlay != overlayNone || m.mem.project != "/home/dev/repos/atlas" || m.mem.sel != 1 {
		t.Errorf("Esc changed the scope or selection: %q sel=%d", m.mem.project, m.mem.sel)
	}
	if !m.memoriesOpen() {
		t.Error("Esc must return to Memories")
	}
}

func TestMemoriesUnknownProjectListsUnassociatedEntries(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	chooseOption(t, m, "p", "Unknown/global")
	if m.mem.project != "unknown" || m.mem.projectScopeLabel() != "Unknown/global" {
		t.Fatalf("scope = %q", m.mem.project)
	}
	for _, e := range m.mem.visibleEntries() {
		if e.ProjectCWD != "" {
			t.Errorf("unknown scope lists associated entry %s", e.ID)
		}
	}
	send(m, "p")
	if label, on := currentOption(m); label != "Unknown/global" || !on {
		t.Errorf("preselected %q, %v", label, on)
	}
	m.Update(key("esc"))
	chooseOption(t, m, "p", "All projects")
	if m.mem.project != "" {
		t.Errorf("All projects left %q", m.mem.project)
	}
}

func TestMemoriesHarnessSelector(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "h")
	if m.overlay != overlaySelector {
		t.Fatal("h must open a selector")
	}
	// Counts follow the chosen project and categories, as in Sessions.
	if got := strings.Join(optionLabels(m), "|"); got != "All harnesses|Claude Code (3)|Codex (1)" {
		t.Fatalf("options = %s", got)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Harness") || !strings.Contains(view, "All harnesses (current)") {
		t.Errorf("harness selector:\n%s", view)
	}
	m.Update(key("esc"))
	if m.mem.harness != "" || m.overlay != overlayNone {
		t.Fatal("Esc must change nothing")
	}
	chooseOption(t, m, "h", "Codex (1)")
	if m.mem.harness != model.ProviderCodex || m.harness != "" {
		t.Fatalf("Memories harness %q, Sessions harness %q", m.mem.harness, m.harness)
	}
	for _, e := range m.mem.visibleEntries() {
		if e.Provider != model.ProviderCodex {
			t.Errorf("non-Codex entry %s", e.ID)
		}
	}
	send(m, "h")
	if m.selCursor != 2 {
		t.Errorf("cursor = %d, want it on Codex", m.selCursor)
	}
	m.Update(key("esc"))
	chooseOption(t, m, "p", "/home/dev/repos/atlas")
	send(m, "h")
	if got := strings.Join(optionLabels(m), "|"); got != "All harnesses|Claude Code (2)|Codex (0)" {
		t.Errorf("in atlas: %s", got)
	}
}

func TestMemoriesProjectSelectorPreselectsTheCarriedScope(t *testing.T) {
	f := newRepoFixture(t)
	repo := repoScope + config.Canonical(f.app+"/.git")
	for _, tc := range []struct{ scope, want string }{
		{"", "All projects"},
		{"current", "Current project"},
		{repo, "app"},
		{dirScope + f.wt, "app-feature"},
		{dirScope + f.sub, "services/api"},
		{f.plain, "plain"},
	} {
		m := groupedModel(t, f.app, f, allFixtureDirs(f)...)
		m.project = tc.scope
		openMemoriesForTest(t, m)
		before := memoryDirs(m, f)
		send(m, "p")
		found := false
		for i, o := range m.selectorOptions() {
			if o.note == "current" {
				if found {
					t.Errorf("scope %q: two current rows", tc.scope)
				}
				found = true
				if o.name != tc.want || i != m.selCursor {
					t.Errorf("scope %q preselects %q (cursor on it: %v), want %q", tc.scope, o.name, i == m.selCursor, tc.want)
				}
			}
		}
		if !found {
			t.Errorf("scope %q: nothing is marked as current", tc.scope)
		}
		m.Update(key("enter")) // choosing it again keeps the same entries
		if got := memoryDirs(m, f); got != before {
			t.Errorf("scope %q: listed %q, then %q", tc.scope, before, got)
		}
	}
}

func TestMemoriesProjectSelectorGroupsRepositories(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.plain, f, allFixtureDirs(f)...)
	openMemoriesForTest(t, m)
	repo := repoScope + config.Canonical(f.app+"/.git")
	for value, want := range map[string]string{
		repo:             wholeRepo,
		dirScope + f.wt:  "app-feature app-feature/docs global",
		dirScope + f.app: "app app/services/api global",
		f.plain:          "global plain",
	} {
		send(m, "p")
		found := false
		for i, o := range m.selectorOptions() {
			if o.value == value {
				m.selCursor, found = i, true
			}
		}
		if !found {
			t.Fatalf("no row for %q", value)
		}
		m.Update(key("enter"))
		if got := memoryDirs(m, f); got != want {
			t.Errorf("%q lists %q, want %q", value, got, want)
		}
	}
}

// A scope can be carried here without any memory being recorded for it.
func TestMemoriesProjectSelectorKeepsACarriedScopeWithoutMemories(t *testing.T) {
	m, _ := memTestModel(t)
	m.project = "/home/dev/repos/quiet"
	openMemoriesForTest(t, m)
	send(m, "p")
	if got := strings.Join(optionLabels(m), "|"); got != "All projects|Current project|/home/dev/repos/quiet|/home/dev/repos/atlas|/home/dev/repos/infra|Unknown/global" {
		t.Fatalf("options = %s", got)
	}
	o := m.selectorOptions()[m.selCursor]
	if o.note != "current" || o.name != "quiet" || o.count != 0 {
		t.Errorf("preselected %+v", o)
	}
}

// A repository with memories in one directory has one row. A scope for
// that directory is the same choice, not a second row that looks alike.
func TestMemoriesProjectSelectorListsTheCarriedDirectoryOnce(t *testing.T) {
	f := newRepoFixture(t)
	repo := repoScope + config.Canonical(f.app+"/.git")
	for _, tc := range []struct {
		name, scope string
		dirs        []string
		want        string // rows after Current project
	}{
		{"main checkout", dirScope + f.app, []string{f.app}, "app 1 current|Unknown/global 2"},
		{"worktree", dirScope + f.wt, []string{f.wt}, "app 1 current|Unknown/global 2"},
		{"directory above the only ones", dirScope + f.wt, []string{f.wt, f.wtSub}, "app 2 current|app-feature/docs 1|Unknown/global 2"},
		{"directory without memories", dirScope + f.sub, []string{f.app}, "api 0 current|app 1|Unknown/global 2"},
	} {
		m := groupedModel(t, f.plain, f, tc.dirs...)
		m.project = tc.scope
		openMemoriesForTest(t, m)
		before := memoryDirs(m, f)
		send(m, "p")
		var rows []string
		repoRow := -1
		for i, o := range m.selectorOptions() {
			if o.value == repo {
				repoRow = i
			}
			if o.name != "All projects" && o.name != "Current project" {
				rows = append(rows, strings.TrimSpace(o.name+" "+itoa(o.count)+" "+o.note))
			}
		}
		if got := strings.Join(rows, "|"); got != tc.want {
			t.Errorf("%s: rows %q, want %q", tc.name, got, tc.want)
		}
		if _, on := currentOption(m); !on {
			t.Errorf("%s: the cursor is not on the current row", tc.name)
		}
		m.selCursor = repoRow
		m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: m.mem.catalog})
		if m.selCursor != repoRow {
			t.Errorf("%s: a refresh moved the cursor from row %d to %d", tc.name, repoRow, m.selCursor)
		}
		m.selCursor = 0
		for i, o := range m.selectorOptions() {
			if o.note == "current" {
				m.selCursor = i
			}
		}
		m.Update(key("enter"))
		if got := memoryDirs(m, f); got != before {
			t.Errorf("%s: choosing the current row lists %q, before %q", tc.name, got, before)
		}
	}
}

// The main checkout has no memories, but its path is also how the
// repository's row is shown.
func TestMemoriesRefreshKeepsRowsWithOnePathApart(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.plain, f, f.wt, f.wtSub)
	m.project = dirScope + f.app
	openMemoriesForTest(t, m)
	send(m, "p")
	options := m.selectorOptions()
	for i, o := range options {
		m.selCursor = i
		m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: m.mem.catalog})
		if m.selCursor != i {
			t.Errorf("a refresh moved the cursor from %q (%s) to row %d of %q", o.name, o.label, m.selCursor, optionLabels(m))
		}
	}
}

func TestMemoriesProjectSelectorCountsAndOrder(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.clone, f.app, f.sub, f.plain)
	m.mem = nil
	openMemoriesForTest(t, m)
	send(m, "p")
	var rows []string
	for _, o := range m.selectorOptions() {
		if !o.sub {
			rows = append(rows, o.name+" "+itoa(o.count)+" "+strings.TrimPrefix(o.label, f.base+"/"))
		}
	}
	// The fixture's first directory is the newest.
	want := "All projects 6 All projects|Current project 2 Current project|app 1 clone/app|app 2 app|plain 1 plain|Unknown/global 2 Unknown/global"
	if got := strings.Join(rows, "|"); got != want {
		t.Errorf("rows\n got %q\nwant %q", got, want)
	}
}

func TestMemoriesHarnessCountsIgnoreTheTextFilter(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "h")
	before := strings.Join(optionLabels(m), "|")
	m.Update(key("esc"))
	send(m, "/")
	typeKeys(m, "zzz-matches-nothing")
	m.Update(key("enter"))
	if n := len(m.mem.visibleEntries()); n != 0 {
		t.Fatalf("the filter still lists %d entries", n)
	}
	send(m, "h")
	if got := strings.Join(optionLabels(m), "|"); got != before {
		t.Errorf("with a filter: %s, want %s", got, before)
	}
}

// The panel must have a line for every row that fits, whatever the
// session list holds.
func TestMemoriesProjectSelectorShowsEveryRow(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, allFixtureDirs(f)...)
	m.sessions = nil
	openMemoriesForTest(t, m)
	send(m, "p")
	view := ansi.Strip(m.View().Content)
	if got, want := strings.Count(view, " memor"), len(m.selectorOptions()); got != want {
		t.Errorf("%d of %d rows are visible:\n%s", got, want, view)
	}
}

func TestMemoriesSelectorsWhileLoading(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 80, 24
	m.mem = &memoriesState{open: true, loading: true, project: "/home/dev/repos/infra"}
	send(m, "p")
	if m.overlay != overlayNone || m.mem.project != "/home/dev/repos/infra" {
		t.Errorf("p before the first load: overlay %v, project %q", m.overlay, m.mem.project)
	}
	send(m, "h")
	if got := strings.Join(optionLabels(m), "|"); got != "All harnesses|Claude Code|Codex" {
		t.Errorf("no counts are known yet: %s", got)
	}
}

// A refresh that finishes under the open selector must not move the
// cursor to another project.
func TestMemoriesRefreshKeepsTheHighlightedProject(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "p")
	for range 3 {
		m.Update(key("down"))
	}
	if got := m.selectorOptions()[m.selCursor].name; got != "infra" {
		t.Fatalf("highlighted %q", got)
	}
	cat := memCatalogFixture()
	newer := cat.Entries[0]
	newer.ID, newer.ProjectCWD, newer.ModTime = "e-new", "/home/dev/repos/zephyr", newer.ModTime.AddDate(0, 1, 0)
	cat.Entries = append([]memory.Entry{newer}, cat.Entries...)
	m.Update(memoriesLoadedMsg{gen: m.mem.loadGen, catalog: cat})
	if got := m.selectorOptions()[m.selCursor].name; got != "infra" {
		t.Errorf("the cursor moved to %q", got)
	}
}

func TestMemoriesProjectSelectorFitsSmallTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {120, 40}} {
		m, _ := memTestModel(t)
		cat := memCatalogFixture()
		for i, dir := range []string{"/home/dev/clients/kiwi/service", "/home/dev/clients/mango/service"} {
			e := cat.Entries[0]
			e.ID, e.ProjectCWD = "same-"+itoa(i), dir
			cat.Entries = append(cat.Entries, e)
		}
		m.deps.loadMemories = (&memLoader{cat: cat}).load
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		openMemoriesForTest(t, m)
		send(m, "p")
		typeKeys(m, "service")
		view := ansi.Strip(m.View().Content)
		if strings.Count(view, "service") < 2 || !strings.Contains(view, "kiwi") || !strings.Contains(view, "mango") {
			t.Errorf("%dx%d: same-named projects cannot be told apart:\n%s", size[0], size[1], view)
		}
		if !strings.Contains(view, "Enter Choose") {
			t.Errorf("%dx%d: hint is not visible:\n%s", size[0], size[1], view)
		}
		for i, line := range strings.Split(view, "\n") {
			if got := ansi.StringWidth(line); got > size[0] {
				t.Errorf("%dx%d: line %d is %d cells wide", size[0], size[1], i, got)
			}
		}
	}
}
