package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// Repository layouts are written by hand, as git lays them out, so the
// tests need no git binary.
func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	mkdirs(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeGitDir writes what both a .git directory and a bare repository hold.
func makeGitDir(t *testing.T, dir string) {
	t.Helper()
	mkdirs(t, filepath.Join(dir, "objects"), filepath.Join(dir, "refs"))
	writeFile(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
}

func makeWorktree(t *testing.T, common, dir string) {
	t.Helper()
	admin := filepath.Join(common, "worktrees", filepath.Base(dir))
	writeFile(t, filepath.Join(admin, "commondir"), "../..\n")
	writeFile(t, filepath.Join(dir, ".git"), "gitdir: "+admin+"\n")
}

// repoFixture is one repository with a subdirectory, a sibling worktree,
// a submodule, an independent clone, and a deleted subdirectory.
type repoFixture struct{ base, app, sub, wt, wtSub, module, clone, gone, plain string }

func newRepoFixture(t *testing.T) repoFixture {
	t.Helper()
	base := config.Canonical(t.TempDir())
	f := repoFixture{base: base, app: filepath.Join(base, "app"), wt: filepath.Join(base, "app-feature"), clone: filepath.Join(base, "clone", "app"), plain: filepath.Join(base, "plain")}
	f.sub, f.wtSub = filepath.Join(f.app, "services", "api"), filepath.Join(f.wt, "docs")
	f.module, f.gone = filepath.Join(f.app, "vendor", "lib"), filepath.Join(f.app, "removed")
	mkdirs(t, f.sub, f.wtSub, f.module, f.plain)
	makeGitDir(t, filepath.Join(f.app, ".git"))
	makeGitDir(t, filepath.Join(f.clone, ".git"))
	makeWorktree(t, filepath.Join(f.app, ".git"), f.wt)
	makeGitDir(t, filepath.Join(f.app, ".git", "modules", "lib"))
	writeFile(t, filepath.Join(f.module, ".git"), "gitdir: ../../.git/modules/lib\n")
	return f
}

func sessionsAt(cwds ...string) []index.SessionRow {
	var rows []index.SessionRow
	for i, cwd := range cwds {
		rows = append(rows, index.SessionRow{SourcePath: "/fictional/" + itoa(i), ID: itoa(i + 1), Provider: model.ProviderCodex, Purpose: "Task " + itoa(i), CWD: cwd, LastActivity: at(15, 11-i)})
	}
	return rows
}

func launchedAt(launchDir, home string, rows []index.SessionRow) *appModel {
	m := newModel(context.Background(), dataDeps{}, nil, launchDir, home, rows)
	m.now = func() time.Time { return testNow }
	m.chooseAutomaticWindow()
	m.width, m.height = 120, 40
	return m
}

func resolve(m *appModel) {
	if cmd := m.resolvePathsCmd(m.sessions); cmd != nil {
		m.Update(cmd())
	}
}

func visibleDirs(m *appModel) string {
	var out []string
	for _, s := range m.visibleSessions() {
		out = append(out, s.CWD)
	}
	return strings.Join(out, " ")
}

func choose(t *testing.T, m *appModel, label string, sub bool) {
	t.Helper()
	m.openSelector(selectorProject)
	for _, o := range m.selectorOptions() {
		if o.label == label && o.sub == sub {
			m.applySelector(o)
			m.overlay = overlayNone
			return
		}
	}
	t.Fatalf("no row %q (sub=%v) in %v", label, sub, optionLabels(m))
}

func TestResolvePathIdentifiesRepositories(t *testing.T) {
	f := newRepoFixture(t)
	common := filepath.Join(f.app, ".git")
	for _, dir := range []string{f.app, f.sub, f.wt, f.wtSub} {
		if got := resolvePath(dir, ""); got.repo != common || got.main != f.app {
			t.Errorf("%s: repo=%q main=%q", dir, got.repo, got.main)
		}
	}
	if got := resolvePath(f.module, ""); got.repo == common || got.repo == "" || got.top != f.module {
		t.Errorf("submodule must be its own project: %+v", got)
	}
	if got := resolvePath(f.clone, ""); got.repo == common || got.repo == "" {
		t.Errorf("independent clone merged: %+v", got)
	}
	if got := resolvePath(f.gone, ""); !got.missing || got.repo != "" {
		t.Errorf("deleted path inherited its parent's repository: %+v", got)
	}
	if got := resolvePath(f.plain, ""); got.missing || got.repo != "" {
		t.Errorf("plain directory: %+v", got)
	}
}

func TestResolvePathBareRepositoryWorktrees(t *testing.T) {
	base := config.Canonical(t.TempDir())
	for _, bare := range []string{filepath.Join(base, "tool.git"), filepath.Join(base, "proj", ".bare")} {
		makeGitDir(t, bare)
		one, two := filepath.Join(filepath.Dir(bare), "one-"+filepath.Base(bare)), filepath.Join(filepath.Dir(bare), "two-"+filepath.Base(bare))
		makeWorktree(t, bare, one)
		makeWorktree(t, bare, two)
		for _, dir := range []string{one, two, bare} {
			if got := resolvePath(dir, ""); got.repo != bare {
				t.Errorf("%s: repo=%q want %q", dir, got.repo, bare)
			}
		}
	}
	// Inside the hidden bare directory the main root is still its container.
	if got := resolvePath(filepath.Join(base, "proj", ".bare"), ""); got.main != filepath.Join(base, "proj") {
		t.Errorf("main root of .bare: %+v", got)
	}
	writeFile(t, filepath.Join(base, "proj", ".git"), "gitdir: ./.bare\n")
	got := resolvePath(filepath.Join(base, "proj"), "")
	if got.repo != filepath.Join(base, "proj", ".bare") || got.main != filepath.Join(base, "proj") {
		t.Errorf("container of a .bare repository: %+v", got)
	}
}

func TestRepositoryRowGroupsDirectoriesAndWorktrees(t *testing.T) {
	f := newRepoFixture(t)
	m := launchedAt(f.plain, "/fictional", sessionsAt(f.app, f.sub, f.wtSub, f.module, f.clone, f.gone, f.base))
	resolve(m)
	m.project = ""
	m.openSelector(selectorProject)
	var rows []string
	for _, o := range m.selectorOptions()[2:] {
		row := strings.TrimPrefix(o.label, f.base)
		if o.sub {
			row = ">" + row
		}
		rows = append(rows, row+"="+itoa(o.count))
	}
	want := "/app=3 >/app/services/api=1 >/app=2 >/app-feature=1 >/app-feature/docs=1 /app/vendor/lib=1 /clone/app=1 /app/removed=1 =1"
	// /app as a child covers itself and the directory inside it.
	got := strings.Join(rows, " ")
	for _, w := range strings.Fields(want) {
		if !strings.Contains(" "+got+" ", " "+w+" ") {
			t.Errorf("missing row %q in %s", w, got)
		}
	}
	if len(rows) != len(strings.Fields(want)) {
		t.Errorf("rows = %s", got)
	}
	m.overlay = overlayNone

	choose(t, m, f.app, false)
	if got, want := visibleDirs(m), f.app+" "+f.sub+" "+f.wtSub; got != want {
		t.Errorf("repository row shows %s", got)
	}
	if m.projectLabel() != "app" {
		t.Errorf("label = %q", m.projectLabel())
	}
	choose(t, m, f.wt, true)
	if got := visibleDirs(m); got != f.wtSub {
		t.Errorf("worktree row shows %s", got)
	}
	choose(t, m, f.sub, true)
	if got := visibleDirs(m); got != f.sub {
		t.Errorf("directory row shows %s", got)
	}
}

func TestSingleDirectoryRepositoryHasOneRow(t *testing.T) {
	f := newRepoFixture(t)
	m := launchedAt(f.plain, "/fictional", sessionsAt(f.sub, f.sub))
	resolve(m)
	m.openSelector(selectorProject)
	options := m.selectorOptions()[2:]
	if len(options) != 1 || options[0].sub || options[0].label != f.sub || options[0].name != "app" || options[0].count != 2 {
		t.Fatalf("rows = %+v", options)
	}
}

func TestProjectQueryReachesSubordinateRows(t *testing.T) {
	f := newRepoFixture(t)
	m := launchedAt(f.plain, "/fictional", sessionsAt(f.app, f.wtSub))
	resolve(m)
	send(m, "p")
	typeKeys(m, "feature docs")
	options := m.selectorOptions()
	if len(options) != 2 || !options[1].sub || options[m.selCursor].label != f.wtSub {
		t.Fatalf("query = %v cursor %d", optionLabels(m), m.selCursor)
	}
}

func TestCurrentProjectCoversLinkedWorktrees(t *testing.T) {
	f := newRepoFixture(t)
	for name, tc := range map[string]struct{ launch, session string }{
		"main checkout, worktree sessions": {f.app, f.wtSub},
		"worktree, main sessions":          {f.wt, f.sub},
		"subdirectory, root sessions":      {f.sub, f.app},
	} {
		m := launchedAt(tc.launch, "/fictional", sessionsAt(tc.session, f.clone, f.module, f.gone, f.base))
		resolve(m)
		if m.project != "current" || visibleDirs(m) != tc.session {
			t.Errorf("%s: project=%q shows %s", name, m.project, visibleDirs(m))
		}
	}
}

func TestResolutionArrivalKeepsSelectionAndChosenScope(t *testing.T) {
	f := newRepoFixture(t)
	rows := sessionsAt(f.wtSub, f.app, f.clone)
	// The user moved before results arrived: nothing is rescoped.
	m := launchedAt(f.plain, "/fictional", rows)
	send(m, "j")
	resolve(m)
	if c, _ := m.selected(); c.row.CWD != f.app || m.project != "" {
		t.Fatalf("selection moved: %q project=%q", c.row.CWD, m.project)
	}
	// A chosen scope survives, and the selection follows its session.
	m = launchedAt(f.app, "/fictional", rows)
	choose(t, m, "All projects", false)
	send(m, "j")
	resolve(m)
	if c, _ := m.selected(); c.row.CWD != f.app || m.project != "" {
		t.Fatalf("scope overridden: %q project=%q", c.row.CWD, m.project)
	}
	// Under Current project a newly included worktree session does not
	// take the selection.
	m = launchedAt(f.app, "/fictional", rows)
	if m.project != "current" || visibleDirs(m) != f.app {
		t.Fatalf("fallback before results: %q %s", m.project, visibleDirs(m))
	}
	resolve(m)
	if c, _ := m.selected(); c.row.CWD != f.app || visibleDirs(m) != f.wtSub+" "+f.app {
		t.Fatalf("after results: selected %q shows %s", c.row.CWD, visibleDirs(m))
	}
}

func TestRescanResolvesNewWorktrees(t *testing.T) {
	f := newRepoFixture(t)
	later := filepath.Join(f.base, "app-later")
	rows := sessionsAt(f.app, later)
	m := launchedAt(f.app, "/fictional", rows)
	resolve(m)
	if visibleDirs(m) != f.app {
		t.Fatalf("missing path grouped: %s", visibleDirs(m))
	}
	makeWorktree(t, filepath.Join(f.app, ".git"), later)
	_, cmd := m.Update(scanDoneMsg{id: 7, sessions: rows})
	if cmd == nil {
		t.Fatal("a scan result must re-resolve paths")
	}
	m.Update(cmd())
	if got := visibleDirs(m); got != f.app+" "+later {
		t.Fatalf("new worktree not grouped: %s", got)
	}
}

func TestInitResolvesPaths(t *testing.T) {
	f := newRepoFixture(t)
	m := launchedAt(f.app, "/fictional", sessionsAt(f.wtSub))
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				run(c)
			}
		case pathsResolvedMsg:
			m.Update(msg)
		}
	}
	run(m.Init())
	if m.project != "current" || len(m.visibleSessions()) != 1 {
		t.Fatalf("project=%q visible=%d", m.project, len(m.visibleSessions()))
	}
}

// A home directory under version control must not swallow unrelated
// directories below it, and neither must the filesystem root.
func TestHomeAndRootAreNotProjectRootsForDescendants(t *testing.T) {
	home := config.Canonical(t.TempDir())
	notes, other := filepath.Join(home, "notes"), filepath.Join(home, "scratch", "x")
	mkdirs(t, notes, other)
	for _, dotfiles := range []bool{false, true} {
		if dotfiles {
			makeGitDir(t, filepath.Join(home, ".git"))
		}
		rows := sessionsAt(home, notes, other)
		// Launched at home: only the home directory's own sessions,
		// both before and after resolution.
		m := launchedAt(home, home, rows)
		for range 2 {
			if m.project != "current" || visibleDirs(m) != home {
				t.Fatalf("dotfiles=%v at home: project=%q shows %s", dotfiles, m.project, visibleDirs(m))
			}
			resolve(m)
		}
		// Launched below home: that directory only.
		m = launchedAt(notes, home, rows)
		resolve(m)
		if visibleDirs(m) != notes {
			t.Fatalf("dotfiles=%v below home: %s", dotfiles, visibleDirs(m))
		}
		m.openSelector(selectorProject)
		for _, o := range m.selectorOptions()[2:] {
			if o.count != 1 || o.sub {
				t.Fatalf("dotfiles=%v: grouped under home: %+v", dotfiles, o)
			}
		}
	}
	root := string(filepath.Separator)
	m := launchedAt(root, home, sessionsAt(root, notes))
	if m.project == "current" && visibleDirs(m) != root {
		t.Fatalf("filesystem root swallowed %s", visibleDirs(m))
	}
}
