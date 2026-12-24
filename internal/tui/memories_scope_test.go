package tui

import (
	"testing"

	"github.com/juanrubio/trailmark/internal/model"
)

func reopenMemories(m *appModel) {
	_, cmd := m.Update(key("m"))
	runMemoryCmds(m, cmd)
}

func TestMemoriesFollowsAChangedSessionScope(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	send(m, "/")
	typeText(m, "o")
	send(m, "enter")
	send(m, "j")
	m.mem.detailScroll = 3
	send(m, "m")
	m.harness, m.project = model.ProviderCodex, "/home/dev/repos/atlas"
	reopenMemories(m)
	if m.mem.harness != model.ProviderCodex || m.mem.project != "/home/dev/repos/atlas" {
		t.Fatalf("scope = %q %q, want the new session scope", m.mem.harness, m.mem.project)
	}
	if m.mem.sel != 0 || m.mem.detailScroll != 0 {
		t.Errorf("sel=%d scroll=%d, want a reset", m.mem.sel, m.mem.detailScroll)
	}
	if m.mem.filterText != "o" {
		t.Errorf("filter text = %q, want it kept", m.mem.filterText)
	}
}

func TestMemoriesSearchFollowsTheAdoptedScope(t *testing.T) {
	m, _ := memTestModel(t)
	openMemoriesForTest(t, m)
	searchFor(t, m, "migration")
	send(m, "m")
	m.harness = model.ProviderCodex
	reopenMemories(m)
	if !m.mem.searchActive || m.mem.searchQuery != "migration" || len(m.mem.matches) != 0 {
		t.Errorf("search %q active=%v matches=%d, want it rerun in the Codex scope", m.mem.searchQuery, m.mem.searchActive, len(m.mem.matches))
	}
}

func TestMemoriesKeepsItsScopeWhileSessionsIsUnchanged(t *testing.T) {
	m, _ := memTestModel(t)
	m.harness = model.ProviderClaudeCode
	openMemoriesForTest(t, m)
	chooseOption(t, m, "h", "Codex (1)") // inside Memories
	chooseOption(t, m, "p", "/home/dev/repos/infra")
	harness, project := m.mem.harness, m.mem.project
	send(m, "m")
	reopenMemories(m)
	if m.mem.harness != harness || m.mem.project != project {
		t.Errorf("scope = %q %q, want %q %q kept", m.mem.harness, m.mem.project, harness, project)
	}
}

func TestMemoriesComparesTheResolvedCurrentProject(t *testing.T) {
	m, _ := memTestModel(t)
	m.project, m.projectRoot, m.projectRootSet = "current", "/home/dev/repos/atlas", true
	openMemoriesForTest(t, m)
	send(m, "m")
	m.projectRoot = "/home/dev/repos/infra" // same label, other directory
	reopenMemories(m)
	if m.mem.project != "/home/dev/repos/infra" || m.mem.scope != "current" {
		t.Errorf("project = %q scope=%q, want the newly resolved root", m.mem.project, m.mem.scope)
	}
}

func TestMemoriesStaysPutAfterFollowingASessionReference(t *testing.T) {
	m, _ := memTestModel(t)
	m.harness = model.ProviderCodex
	openMemoriesForTest(t, m)
	chooseOption(t, m, "h", "All harnesses") // inside Memories
	selectMemoryForTest(t, m, "e-note")
	e, _ := m.mem.selectedEntry()
	// Following the reference clears the session filters itself,
	// which is not the user choosing a new scope.
	for _, action := range memRefActions(e) {
		if action.sessionID != "" {
			m.followMemRef(e, action)
		}
	}
	if m.memoriesOpen() {
		t.Fatal("the reference must open its session")
	}
	reopenMemories(m)
	if got, _ := m.mem.selectedEntry(); got.ID != "e-note" {
		t.Errorf("selected %q after returning, want e-note", got.ID)
	}
}
