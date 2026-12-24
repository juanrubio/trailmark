package scan_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

// fixture is one scanner over synthetic Claude logs in a temp tree.
type fixture struct {
	t    *testing.T
	base string
	ix   *index.Index
	sc   *scan.Scanner
}

func newFixture(t *testing.T, cfg *config.Config) *fixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	if cfg == nil {
		cfg = &config.Config{DisableDefaultRoots: true}
	}
	return &fixture{t: t, base: base, ix: ix, sc: newScanner(ix, cfg)}
}

func (f *fixture) path(rel string) string { return filepath.Join(f.base, rel) }

func (f *fixture) root(rel string) config.Root {
	return config.Root{Provider: model.ProviderClaudeCode, Path: f.path(rel)}
}

// write puts a one-message session named after the file at rel,
// recorded in the working directory cwd.
func (f *fixture) write(rel, cwd string) {
	f.t.Helper()
	path := f.path(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	body := fmt.Sprintf(`{"type":"user","sessionId":%q,"cwd":%q,"message":{"role":"user","content":"Synthetic task"}}`+"\n", name, cwd)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) scan() scan.Stats {
	f.t.Helper()
	stats, err := f.sc.Scan(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return stats
}

// indexed checks the indexed logs, named relative to the fixture.
func (f *fixture) indexed(step string, want ...string) {
	f.t.Helper()
	paths, err := f.ix.SourcePaths(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	got := []string{}
	for _, p := range paths {
		rel, err := filepath.Rel(f.base, p)
		if err != nil {
			f.t.Fatal(err)
		}
		got = append(got, filepath.ToSlash(rel))
	}
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("%s: indexed = %v, want %v", step, got, want)
	}
}

func (f *fixture) lock(rel string) {
	f.t.Helper()
	if os.Geteuid() == 0 {
		f.t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(f.path(rel), 0); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = os.Chmod(f.path(rel), 0o755) })
}

func TestUnreadableFolderDoesNotStopItsRoot(t *testing.T) {
	f := newFixture(t, nil)
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.write("root/a/x.jsonl", "/work/p")
	f.write("root/b/y.jsonl", "/work/p")
	f.write("root/c/z.jsonl", "/work/p")
	f.scan()
	f.indexed("first scan", "root/a/x.jsonl", "root/b/y.jsonl", "root/c/z.jsonl")

	f.lock("root/b")
	f.write("root/c/new.jsonl", "/work/p")
	if err := os.Remove(f.path("root/c/z.jsonl")); err != nil {
		t.Fatal(err)
	}
	stats := f.scan()
	f.indexed("b unreadable", "root/a/x.jsonl", "root/b/y.jsonl", "root/c/new.jsonl")
	if !slices.Equal(stats.FailedRoots, []string{f.path("root/b")}) || stats.Pruned != 1 {
		t.Errorf("FailedRoots = %v Pruned = %d, want the folder reported and one deletion", stats.FailedRoots, stats.Pruned)
	}
}

func TestFolderDeletedDuringScanDoesNotStopIt(t *testing.T) {
	f := newFixture(t, nil)
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.write("root/b/y.jsonl", "/work/p")
	f.write("root/c/z.jsonl", "/work/p")
	f.scan()
	f.write("root/c/new.jsonl", "/work/p")
	f.sc.Observer = func(p scan.Progress) {
		if p.Phase == "discovering" && p.Path == f.path("root/b") {
			_ = os.RemoveAll(p.Path)
		}
	}
	stats := f.scan()
	f.indexed("deleted mid-scan", "root/b/y.jsonl", "root/c/z.jsonl", "root/c/new.jsonl")
	if len(stats.FailedRoots) != 0 {
		t.Errorf("FailedRoots = %v, want none for a deleted folder", stats.FailedRoots)
	}
	f.sc.Observer = nil
	f.scan()
	f.indexed("next scan", "root/c/z.jsonl", "root/c/new.jsonl")
}

func (f *fixture) move(from, to string) {
	f.t.Helper()
	if err := os.Rename(f.path(from), f.path(to)); err != nil {
		f.t.Fatal(err)
	}
}

// linkHops is how many links f.link puts between a name and its target.
var linkHops = 1

func (f *fixture) link(target, name string) {
	f.t.Helper()
	to := f.path(target)
	for hop := range linkHops {
		from := f.path(name)
		if hop < linkHops-1 {
			from = f.path(filepath.Join("hops", strings.ReplaceAll(name, "/", "-")+strconv.Itoa(hop)))
		}
		if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.Symlink(to, from); err != nil {
			f.t.Fatal(err)
		}
		to = from
	}
}

func (f *fixture) status(rel string) string {
	f.t.Helper()
	statuses, err := f.sc.RootStatuses(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return statuses[f.path(rel)].State
}

func TestMissingSymlinkedRootKeepsItsSessions(t *testing.T) {
	f := newFixture(t, nil)
	f.write("disk/logs/x.jsonl", "/work/p")
	f.link("disk/logs", "root")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()

	f.move("disk", "unplugged")
	stats := f.scan()
	f.indexed("target gone", "disk/logs/x.jsonl")
	if !slices.Equal(stats.FailedRoots, []string{f.path("root")}) || f.status("disk/logs") != "unavailable" {
		t.Errorf("FailedRoots = %v status = %q, want the root reported", stats.FailedRoots, f.status("disk/logs"))
	}

	f.sc.Config.Roots = nil
	f.scan()
	f.indexed("root removed while missing")
}

func TestMissingDefaultRootKeepsItsSessions(t *testing.T) {
	f := newFixture(t, nil)
	t.Setenv("HOME", f.path("home"))
	t.Setenv("TRAILMARK_CONFIG_DIR", f.path("cfg"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	f.write("home/.claude/projects/p/x.jsonl", "/work/p")
	load := func() {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		f.sc.Config = cfg
	}
	load()
	f.scan()

	f.move("home/.claude", "home/away")
	load() // a fresh start no longer detects the folder
	stats := f.scan()
	stats = f.scan() // and keeps reporting it
	f.indexed("default root gone", "home/.claude/projects/p/x.jsonl")
	root := f.path("home/.claude/projects")
	// The Codex and Antigravity folders never existed, so are not named.
	if !slices.Equal(stats.FailedRoots, []string{root}) || f.status("home/.claude/projects") != "unavailable" {
		t.Errorf("FailedRoots = %v status = %q, want only the Claude root", stats.FailedRoots, f.status("home/.claude/projects"))
	}
	roots, err := f.sc.Roots(context.Background(), f.sc.Config)
	if err != nil || len(roots) != 1 || roots[0].Path != root {
		t.Errorf("Roots = %+v, %v; want the missing default listed", roots, err)
	}

	f.sc.Config.DisableDefaultRoots = true
	f.scan()
	f.indexed("defaults disabled")
}

func TestExclusionsReachSessionsThatCannotBeVisited(t *testing.T) {
	f := newFixture(t, nil)
	f.sc.Config.Roots = []config.Root{f.root("gone"), f.root("locked")}
	f.write("gone/by-path/a.jsonl", "/work/keep")
	f.write("gone/by-cwd/b.jsonl", "/work/private/app")
	f.write("gone/kept/c.jsonl", "/work/keep")
	f.write("locked/sub/d.jsonl", "/work/private")
	f.write("locked/sub/e.jsonl", "/work/keep")
	f.scan()

	f.move("gone", "moved")
	f.lock("locked/sub")
	f.sc.Config.Exclusions = []string{f.path("gone/by-path"), "/work/private"}
	stats := f.scan()
	f.indexed("excluded while unavailable", "gone/kept/c.jsonl", "locked/sub/e.jsonl")
	if stats.Excluded != 3 {
		t.Errorf("Excluded = %d, want 3", stats.Excluded)
	}
}

func TestExclusionRemovesAChangedLogThatCannotBeRead(t *testing.T) {
	f := newFixture(t, nil)
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.write("root/x.jsonl", "/work/private")
	f.scan()
	f.write("root/x.jsonl", "/work/private/changed")
	f.lock("root/x.jsonl")
	f.sc.Config.Exclusions = []string{"/work/private"}
	f.scan()
	f.indexed("unreadable and excluded")
}
