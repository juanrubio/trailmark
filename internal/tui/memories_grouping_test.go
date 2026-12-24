package tui

import (
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/memory"
)

// groupedModel launches in the repository with sessions in its main
// root only, and one memory recorded in each of dirs, newest first.
func groupedModel(t *testing.T, launchDir string, f repoFixture, dirs ...string) *appModel {
	t.Helper()
	m := launch(launchDir, "/fictional/home", sessionsAt(f.app, f.sub, f.plain))
	resolve(m)
	cat := &memory.Catalog{Sources: []memory.SourceStatus{{State: "ok"}}}
	for i, dir := range dirs {
		e := navEntry(itoa(i), "x")
		e.ProjectCWD, e.ModTime = dir, time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC).Add(-time.Duration(i)*time.Hour)
		cat.Entries = append(cat.Entries, e)
	}
	global := navEntry("global", "x")
	global.ProjectEvidence = "global"
	cat.Entries = append(cat.Entries, global, navEntry("unknown", "x"))
	loader := &memLoader{cat: cat}
	m.deps.loadMemories = loader.load
	m.deps.snapshotConfig = func() *config.Config { return &config.Config{} }
	return m
}

// memoryDirs names the recorded directories listed, relative to base.
func memoryDirs(m *appModel, f repoFixture) string {
	var out []string
	for _, e := range m.mem.visibleEntries() {
		switch {
		case e.ProjectCWD != "":
			out = append(out, strings.TrimPrefix(e.ProjectCWD, f.base+"/"))
		default:
			out = append(out, e.ID)
		}
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func allFixtureDirs(f repoFixture) []string {
	return []string{f.base, f.app, f.sub, f.wt, f.wtSub, f.clone, f.plain}
}

const wholeRepo = "app app-feature app-feature/docs app/services/api global"

func TestMemoriesCurrentProjectGroupsLikeSessions(t *testing.T) {
	f := newRepoFixture(t)
	// Launched in a linked worktree that no session has recorded.
	m := groupedModel(t, f.wt, f, allFixtureDirs(f)...)
	m.project = "current"
	openMemoriesForTest(t, m)
	if got := memoryDirs(m, f); got != wholeRepo {
		t.Errorf("Current project lists %q, want %q", got, wholeRepo)
	}
	if got := m.mem.projectScopeLabel(); got != "Current project" {
		t.Errorf("label = %q", got)
	}
}

func TestMemoriesRepositoryAndDirectoryScopes(t *testing.T) {
	f := newRepoFixture(t)
	repo := repoScope + config.Canonical(f.app+"/.git")
	for scope, want := range map[string]string{
		repo:             wholeRepo,
		dirScope + f.wt:  "app-feature app-feature/docs global",
		dirScope + f.sub: "app/services/api global",
		f.plain:          "global plain",
	} {
		m := groupedModel(t, f.plain, f, allFixtureDirs(f)...)
		m.project = scope
		openMemoriesForTest(t, m)
		if got := memoryDirs(m, f); got != want {
			t.Errorf("scope %q lists %q, want %q", scope, got, want)
		}
		if got, sessions := m.mem.projectScopeLabel(), m.projectLabel(); got != sessions {
			t.Errorf("scope %q label = %q, Sessions shows %q", scope, got, sessions)
		}
	}
}

func TestMemoriesRegroupKeepsTheSelectedEntry(t *testing.T) {
	f := newRepoFixture(t)
	// The worktree is newer than the main root, so it lands above it
	// once resolved; before that only containment applies.
	m := groupedModel(t, f.app, f, f.wt, f.app)
	m.project = "current"
	_, load := m.Update(key("m"))
	_, after := m.Update(load())
	if got := memoryDirs(m, f); got != "app global" {
		t.Fatalf("before resolution %q, want containment", got)
	}
	m.mem.detailScroll = 1
	selected, _ := m.mem.selectedEntry()
	runMemoryCmds(m, after)
	if got := memoryDirs(m, f); got != "app app-feature global" {
		t.Fatalf("after resolution %q", got)
	}
	if got, _ := m.mem.selectedEntry(); got.ID != selected.ID || m.mem.detailScroll != 1 {
		t.Errorf("selection moved from %q to %q (scroll %d)", selected.ID, got.ID, m.mem.detailScroll)
	}
}

func TestMemoriesProjectKeyCyclesExactDirectories(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.app, f.sub)
	m.project = "current"
	openMemoriesForTest(t, m)
	send(m, "p")
	if got := memoryDirs(m, f); got != "app/services/api global" {
		t.Errorf("p from the repository root lists %q, want the next exact directory", got)
	}
}

// runMemoryCmds delivers a command's message, and whatever follows
// from it, to the model.
func runMemoryCmds(m *appModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			runMemoryCmds(m, c)
		}
		return
	}
	_, next := m.Update(msg)
	runMemoryCmds(m, next)
}

func TestLaterResolutionStillCoversPendingSessions(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.app)
	m.project = "current"
	// A scan found a session in a worktree and parked its rows; the
	// resolution it asked for is overtaken by the memory load's.
	m.pending, m.hasPending = sessionsAt(f.app, f.wt), true
	overtaken := m.resolvePathsCmd(m.sessions, m.pending)
	delete(m.paths, f.wt)
	openMemoriesForTest(t, m)
	m.Update(overtaken())
	if info, ok := m.paths[f.wt]; !ok || info.repo == "" {
		t.Errorf("the parked session's directory was never resolved: %+v", info)
	}
}

func TestMemoriesRegroupWhileTypingKeepsTheSelection(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.app, f.sub, f.wt)
	openMemoriesForTest(t, m)
	searchFor(t, m, "x")
	send(m, "j")
	send(m, "j")
	before, _ := m.mem.selectedEntry()
	send(m, "s")
	typeText(m, "nothing matches this")
	runMemoryCmds(m, m.resolvePathsCmd(m.sessions))
	send(m, "esc")
	if after, _ := m.mem.selectedEntry(); after.ID != before.ID {
		t.Errorf("selection moved from %q to %q", before.ID, after.ID)
	}
}

func TestMemoriesFilterCancelAfterRegroupRestoresTheEntry(t *testing.T) {
	f := newRepoFixture(t)
	m := groupedModel(t, f.app, f, f.wt, f.app, f.sub)
	m.project = "current"
	_, load := m.Update(key("m"))
	_, after := m.Update(load())
	send(m, "j")
	before, _ := m.mem.selectedEntry()
	send(m, "/")
	typeText(m, "Note")
	runMemoryCmds(m, after) // the worktree entry now sorts first
	send(m, "esc")
	if got, _ := m.mem.selectedEntry(); got.ID != before.ID {
		t.Errorf("selection moved from %q to %q", before.ID, got.ID)
	}
}
