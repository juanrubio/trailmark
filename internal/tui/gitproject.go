package tui

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
)

// Project scopes other than "", "current", and an exact directory. A path
// cannot hold NUL, so neither prefix can collide with one.
const (
	repoScope = "\x00repo:" // every directory and worktree of one repository
	dirScope  = "\x00dir:"  // one directory below a repository, and inside it
)

// pathInfo is what the filesystem says about one recorded directory.
type pathInfo struct {
	missing bool
	repo    string // canonical Git common directory; "" outside a repository
	top     string // worktree root holding the path
	main    string // the repository's main root
	linked  bool   // found through a linked worktree
}

type pathsResolvedMsg struct {
	gen   int
	paths map[string]pathInfo
}

// resolvePath reads Git's on-disk layout to find the repository holding
// path; no git binary runs. It stats, so it belongs in a command, not in
// rendering or filtering. A missing path belongs to no repository, even
// when a parent that still exists does.
func resolvePath(path, home string) pathInfo {
	if !filepath.IsAbs(path) {
		return pathInfo{missing: true}
	}
	path = filepath.Clean(path)
	if _, err := os.Stat(path); err != nil {
		return pathInfo{missing: true}
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		// The home directory and the filesystem root are never the
		// project of what lies below them.
		if dir != path && (isFilesystemRoot(dir) || (home != "" && config.Canonical(dir) == home)) {
			break
		}
		if common, linked, ok := gitCommonDir(dir); ok {
			info := pathInfo{repo: config.Canonical(common), top: dir, main: dir, linked: linked}
			// A .git or .bare directory belongs to the folder holding it;
			// any other bare repository is its own root.
			base := filepath.Base(common)
			hidden := base == ".git" || base == ".bare"
			switch {
			case common == dir && hidden:
				info.main = filepath.Dir(dir)
			case linked && hidden:
				info.main = filepath.Dir(info.repo)
			case linked:
				info.main = info.repo
			}
			return info
		}
		if isFilesystemRoot(dir) {
			break
		}
	}
	return pathInfo{}
}

func isFilesystemRoot(dir string) bool { return filepath.Dir(dir) == dir }

// gitCommonDir reports the Git common directory dir is the root of.
func gitCommonDir(dir string) (common string, linked, ok bool) {
	marker := filepath.Join(dir, ".git")
	if fi, err := os.Stat(marker); err == nil {
		if fi.IsDir() {
			return marker, false, true
		}
		target, found := strings.CutPrefix(readGitFile(marker), "gitdir:")
		if !found {
			return "", false, false
		}
		gitDir := joinPath(dir, strings.TrimSpace(target))
		if shared := readGitFile(filepath.Join(gitDir, "commondir")); shared != "" {
			return joinPath(gitDir, shared), true, true
		}
		return gitDir, false, true // a submodule or separate git directory
	}
	if isBareRepository(dir) {
		return dir, false, true
	}
	return "", false, false
}

func isBareRepository(dir string) bool {
	for name, wantDir := range map[string]bool{"HEAD": false, "objects": true, "refs": true} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || fi.IsDir() != wantDir {
			return false
		}
	}
	return true
}

// readGitFile returns the trimmed text of a small regular file, or "".
func readGitFile(path string) string {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return "" // never block opening a pipe
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func joinPath(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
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
		paths := make(map[string]pathInfo, len(dirs))
		for _, dir := range dirs {
			paths[dir] = resolvePath(dir, home)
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
	add := func(info pathInfo) {
		if info.repo != "" && (repos[info.repo] == "" || !info.linked) {
			repos[info.repo] = info.main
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
	if root == m.home || root == m.realHome || isFilesystemRoot(root) {
		return dir != "" && dir == root
	}
	return withinDir(dir, root)
}

// inRepo falls back to containment in root until dir has been resolved.
func (m *appModel) inRepo(dir, repo, root string) bool {
	if info, ok := m.paths[dir]; ok {
		return info.repo == repo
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
