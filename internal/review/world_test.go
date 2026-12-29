package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
	"github.com/juanrubio/trailmark/internal/scan"
)

// world is a made-up machine: folders, logs of the three harnesses as
// they write them, and an index filled by a real scan.
type world struct {
	t     *testing.T
	base  string // holds everything
	home  string
	cfg   *config.Config
	ix    *index.Index
	store Store
	now   time.Time
	line  time.Time // of the next message
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := config.Canonical(t.TempDir())
	w := &world{t: t, base: base, home: filepath.Join(base, "home"), store: Store{Dir: filepath.Join(base, "home", "data-reviews")}}
	w.line = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.now = time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	w.cfg = &config.Config{DisableDefaultRoots: true, Roots: []config.Root{
		{Path: w.claudeRoot(), Provider: model.ProviderClaudeCode},
		{Path: filepath.Join(w.home, "codex", "sessions"), Provider: model.ProviderCodex},
		{Path: filepath.Join(w.home, "agy", "brain"), Provider: model.ProviderAgy},
	}}
	for _, root := range w.cfg.Roots {
		w.mkdir(root.Path)
	}
	ix, err := index.Open(filepath.Join(w.home, "data", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	w.ix = ix
	return w
}

func (w *world) claudeRoot() string { return filepath.Join(w.home, "claude", "projects") }

func (w *world) mkdir(dirs ...string) {
	w.t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if !filepath.IsAbs(path) {
		w.t.Fatalf("%q is not in the made-up world", path)
	}
	w.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// repository makes a Git repository by hand, worktree one more checkout.
func (w *world) repository(name string) string {
	w.t.Helper()
	dir := filepath.Join(w.base, name)
	w.gitDir(filepath.Join(dir, ".git"))
	return dir
}

func (w *world) gitDir(dir string) {
	w.mkdir(filepath.Join(dir, "objects"), filepath.Join(dir, "refs"))
	w.write(filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
}

func (w *world) worktree(repository, name string) string {
	w.t.Helper()
	dir, admin := filepath.Join(w.base, name), filepath.Join(repository, ".git", "worktrees", filepath.Base(name))
	w.write(filepath.Join(admin, "commondir"), "../..\n")
	w.write(filepath.Join(dir, ".git"), "gitdir: "+admin+"\n")
	return dir
}

// say is one line of a log.
type say = reviewtest.Say

var typed, answer, call, result = reviewtest.User, reviewtest.Agent, reviewtest.Call, reviewtest.Output

// session is the next one, a minute for each line.
func (w *world) session(id, cwd string, lines []say) reviewtest.Session {
	s := reviewtest.Session{ID: id, CWD: cwd, Start: w.line, Steps: lines}
	w.line = w.line.Add(time.Duration(len(lines)) * time.Minute)
	return s
}

func (w *world) claude(id, cwd string, lines ...say) string {
	w.t.Helper()
	return w.claudeAt(filepath.Join(w.claudeRoot(), "work", id+".jsonl"), id, cwd, lines...)
}

func (w *world) claudeAt(path, id, cwd string, lines ...say) string {
	w.t.Helper()
	return w.written(path, w.session(id, cwd, lines).Claude(path))
}

func (w *world) codex(id, cwd string, lines ...say) string {
	w.t.Helper()
	path := filepath.Join(w.home, "codex", "sessions", "2026", "12", "01", "rollout-"+id+".jsonl")
	return w.written(path, w.session(id, cwd, lines).Codex(path))
}

func (w *world) agy(id, cwd string, lines ...say) string {
	w.t.Helper()
	return w.written("", w.session(id, cwd, lines).Agy(filepath.Join(w.home, "agy")))
}

func (w *world) written(path string, err error) string {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
	return path
}

func (w *world) scan() {
	w.t.Helper()
	sc := &scan.Scanner{Index: w.ix, Adapters: scan.DefaultAdapters(), Config: w.cfg}
	if _, err := sc.Scan(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) project(cwd string) Project {
	w.t.Helper()
	p, err := ProjectAt(cwd, w.home)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// plan scans and says what a review would read.
func (w *world) plan(cwd string) *Plan {
	w.t.Helper()
	w.scan()
	return w.planOf(cwd, Options{})
}

func (w *world) planOf(cwd string, o Options) *Plan {
	w.t.Helper()
	plan, err := w.store.Plan(context.Background(), w.ix, w.project(cwd), o)
	if err != nil {
		w.t.Fatal(err)
	}
	return plan
}

var skill = fstest.MapFS{"SKILL.md": {Data: []byte("the skill")}, "format.md": {Data: []byte("the format")}}

// start writes the folder of a review.
func (w *world) start(plan *Plan) string {
	w.t.Helper()
	folder, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderClaudeCode, Skill: skill, Now: w.now})
	if err != nil {
		w.t.Fatal(err)
	}
	return folder
}

// finish writes findings as an agent does, and lets Trailmark finish
// the review. Without files, all of them were read.
func (w *world) finish(cwd, folder, findings string, files ...string) Result {
	w.t.Helper()
	if files == nil {
		files = conversationFiles(w.t, folder)
	}
	text := "# Findings\n\nStatus: finished\n\n## Read\n\n"
	for _, f := range files {
		text += "- " + f + "\n"
	}
	w.write(filepath.Join(folder, "findings.md"), text+"\n## Findings\n\n"+findings)
	result, err := w.store.Finish(context.Background(), w.ix, w.project(cwd), filepath.Base(folder), w.now, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return result
}

func conversationFiles(t *testing.T, folder string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "sessions", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		files[i] = "sessions/" + filepath.Base(f)
	}
	return files
}

func read(t *testing.T, elements ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(elements...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// parts names what a plan reads: the ID of each session and its first
// and last new message.
func parts(p *Plan) string {
	var out []string
	for _, part := range p.Parts {
		out = append(out, fmt.Sprintf("%s:%d-%d", part.Session.ID, part.From, part.To))
	}
	return strings.Join(out, " ")
}

func wantParts(t *testing.T, when string, p *Plan, want string) {
	t.Helper()
	if got := parts(p); got != want {
		t.Errorf("%s: reads %q, want %q", when, got, want)
	}
}
