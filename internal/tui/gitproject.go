package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/project"
)

// Project scopes other than "", "current", and an exact directory. A path
// cannot hold NUL, so neither prefix can collide with one.
const (
	repoScope = "\x00repo:" // every directory and worktree of one repository
	dirScope  = "\x00dir:"  // one directory below a repository, and inside it
)

type pathsResolvedMsg struct {
	gen   int
	paths map[string]project.Info
}

// resolvePathsCmd resolves every distinct session and memory directory
// off the update loop. Each scan and memory load asks again, so new
// worktrees are noticed. Every request covers all directories known at
// the time, so a newer result may safely supersede an older one.
func (m *appModel) resolvePathsCmd(lists ...[]index.SessionRow) tea.Cmd {
	seen := map[string]bool{}
	var dirs []string
	add := func(dir string) {
		if dir != "" && !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	// Rows parked until the next refresh are included whoever asks, so
	// that a newer request covers what an older one asked for.
	for _, rows := range append(lists, m.pending) {
		for _, row := range rows {
			add(row.CWD)
		}
	}
	for _, dir := range m.memoryDirs() {
		add(dir)
	}
	if len(dirs) == 0 {
		return nil
	}
	m.pathsGen++
	gen, home := m.pathsGen, m.realHome
	return func() tea.Msg {
		paths := make(map[string]project.Info, len(dirs))
		for _, dir := range dirs {
			paths[dir] = project.Resolve(dir, home)
		}
		return pathsResolvedMsg{gen: gen, paths: paths}
	}
}

// onPathsResolved regroups projects without moving the selection or
// replacing a scope the user chose.
func (m *appModel) onPathsResolved(msg pathsResolvedMsg) {
	if msg.gen < m.pathsApplied {
		return // a newer resolution already landed
	}
	m.pathsApplied = msg.gen
	keep := ""
	if c, ok := m.selected(); ok {
		keep = c.row.SourcePath
	}
	highlighted := m.highlightedProject()
	keepMemory := m.selectedMemoryID()
	for dir, info := range msg.paths {
		m.paths[dir] = info
	}
	m.indexRepositories()
	m.invalidateCards()
	m.regroupMemories(keepMemory)
	// Until the user acts, a scope nobody has replaced is still the
	// launch default, and is decided again with the repositories known.
	if !m.interacted && !m.manualProject && m.project == m.autoProject {
		m.project, m.autoProject = "", ""
		m.applyLaunchProjectDefault()
		m.chooseAutomaticWindow()
	}
	found := false
	for i, c := range m.cards() {
		if c.row.SourcePath == keep {
			m.sel, found = i, true
			break
		}
	}
	if !found {
		m.endFullScreen()
		m.clampSelection()
	}
	m.highlightProject(highlighted)
	m.refreshDetail()
}

// indexRepositories records each repository's main root, preferring what
// a checkout says over what a linked worktree implies.
func (m *appModel) indexRepositories() {
	repos := map[string]string{}
	add := func(info project.Info) {
		if info.Repo != "" && (repos[info.Repo] == "" || !info.Linked) {
			repos[info.Repo] = info.Main
		}
	}
	add(m.launch)
	for _, info := range m.paths {
		add(info)
	}
	m.repos = repos
}

// underDir is path containment, except that the home directory and the
// filesystem root match only themselves.
func (m *appModel) underDir(dir, root string) bool {
	if root == m.home || root == m.realHome || project.IsFilesystemRoot(root) {
		return dir != "" && dir == root
	}
	return withinDir(dir, root)
}

// inRepo falls back to containment in root until dir has been resolved.
func (m *appModel) inRepo(dir, repo, root string) bool {
	if info, ok := m.paths[dir]; ok {
		return info.Repo == repo
	}
	return root != "" && m.underDir(dir, root)
}

// projectPath is the directory standing for the selected project scope.
func (m *appModel) projectPath() string { return m.scopePath(m.project) }

func (m *appModel) scopePath(scope string) string {
	if key, ok := strings.CutPrefix(scope, repoScope); ok {
		return m.repos[key]
	}
	return strings.TrimPrefix(scope, dirScope)
}

func repoName(main string) string {
	name := projectName(main)
	if trimmed := strings.TrimSuffix(name, ".git"); trimmed != "" {
		return trimmed
	}
	return name
}
