package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
)

// Repository layouts are written by hand, as git lays them out, so the
// tests need no git binary.
func write(t *testing.T, path, content string) {
	t.Helper()
	mkdirs(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// makeGitDir writes what both a .git directory and a bare repository hold.
func makeGitDir(t *testing.T, dir string) {
	t.Helper()
	mkdirs(t, filepath.Join(dir, "objects"), filepath.Join(dir, "refs"))
	write(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
}

func makeWorktree(t *testing.T, common, dir string) {
	t.Helper()
	admin := filepath.Join(common, "worktrees", filepath.Base(dir))
	write(t, filepath.Join(admin, "commondir"), "../..\n")
	write(t, filepath.Join(dir, ".git"), "gitdir: "+admin+"\n")
}

func TestResolveIdentifiesRepositories(t *testing.T) {
	base := config.Canonical(t.TempDir())
	app, tree, clone, plain := filepath.Join(base, "app"), filepath.Join(base, "app-feature"), filepath.Join(base, "clone", "app"), filepath.Join(base, "plain")
	sub, treeSub, module := filepath.Join(app, "services", "api"), filepath.Join(tree, "docs"), filepath.Join(app, "vendor", "lib")
	common := filepath.Join(app, ".git")
	mkdirs(t, sub, treeSub, module, plain)
	makeGitDir(t, common)
	makeGitDir(t, filepath.Join(clone, ".git"))
	makeWorktree(t, common, tree)
	makeGitDir(t, filepath.Join(common, "modules", "lib"))
	write(t, filepath.Join(module, ".git"), "gitdir: ../../.git/modules/lib\n")
	for dir, linked := range map[string]bool{app: false, sub: false, tree: true, treeSub: true} {
		if got := Resolve(dir, ""); got.Repo != common || got.Main != app || got.Linked != linked {
			t.Errorf("%s: repo=%q main=%q", dir, got.Repo, got.Main)
		}
	}
	if got := Resolve(module, ""); got.Repo == common || got.Repo == "" || got.Top != module {
		t.Errorf("submodule must be its own project: %+v", got)
	}
	if got := Resolve(clone, ""); got.Repo == common || got.Repo == "" {
		t.Errorf("independent clone merged: %+v", got)
	}
	if got := Resolve(filepath.Join(app, "removed"), ""); !got.Missing || got.Repo != "" {
		t.Errorf("deleted path inherited its parent's repository: %+v", got)
	}
	if got := Resolve(plain, ""); got.Missing || got.Repo != "" {
		t.Errorf("plain directory: %+v", got)
	}
}

func TestResolveBareRepositoryWorktrees(t *testing.T) {
	base := config.Canonical(t.TempDir())
	for _, bare := range []string{filepath.Join(base, "tool.git"), filepath.Join(base, "proj", ".bare")} {
		makeGitDir(t, bare)
		one, two := filepath.Join(filepath.Dir(bare), "one-"+filepath.Base(bare)), filepath.Join(filepath.Dir(bare), "two-"+filepath.Base(bare))
		makeWorktree(t, bare, one)
		makeWorktree(t, bare, two)
		for _, dir := range []string{one, two, bare} {
			if got := Resolve(dir, ""); got.Repo != bare {
				t.Errorf("%s: repo=%q want %q", dir, got.Repo, bare)
			}
		}
	}
	// Inside the hidden bare directory the main root is still its container.
	if got := Resolve(filepath.Join(base, "proj", ".bare"), ""); got.Main != filepath.Join(base, "proj") {
		t.Errorf("main root of .bare: %+v", got)
	}
	write(t, filepath.Join(base, "proj", ".git"), "gitdir: ./.bare\n")
	got := Resolve(filepath.Join(base, "proj"), "")
	if got.Repo != filepath.Join(base, "proj", ".bare") || got.Main != filepath.Join(base, "proj") {
		t.Errorf("container of a .bare repository: %+v", got)
	}
}

func TestResolveStopsAtTheHomeFolder(t *testing.T) {
	home := config.Canonical(t.TempDir())
	below := filepath.Join(home, "notes")
	mkdirs(t, below)
	makeGitDir(t, filepath.Join(home, ".git"))
	if got := Resolve(below, home); got.Missing || got.Repo != "" {
		t.Errorf("a folder in a home folder that is a repository: %+v", got)
	}
	if got := Resolve(home, home); got.Repo != filepath.Join(home, ".git") {
		t.Errorf("the home folder itself: %+v", got)
	}
	if got := Resolve("relative", home); !got.Missing {
		t.Errorf("a relative path: %+v", got)
	}
}
