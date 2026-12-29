package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
	"github.com/juanrubio/trailmark/internal/scan"
	"github.com/juanrubio/trailmark/skills"
)

// reviewMachine has the made-up project lantern with its logs, an index,
// and programs named after two of the three harnesses.
type reviewMachine struct {
	*systemReviewer
	base, dir string
}

func newReviewMachine(t *testing.T) reviewMachine {
	t.Helper()
	base := config.Canonical(t.TempDir())
	t.Setenv("TRAILMARK_CONFIG_DIR", filepath.Join(base, "config"))
	project := reviewtest.In(base)
	if err := project.Make(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(c *config.Config) error {
		c.DisableDefaultRoots, c.Roots = true, project.Config.Roots
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(base, "data", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	bin := filepath.Join(base, "bin")
	script(t, filepath.Join(bin, "claude"), "exit 0")
	script(t, filepath.Join(bin, "codex"), "exit 0")
	scanner := &scan.Scanner{Index: ix, Adapters: scan.DefaultAdapters(), Config: cfg}
	return reviewMachine{base: base, dir: project.Dir, systemReviewer: &systemReviewer{
		cfg: cfg, ix: ix, store: review.Store{Dir: filepath.Join(base, "data-reviews")},
		launches: launch.Store{Dir: filepath.Join(base, "data", "launches")}, home: filepath.Join(base, "home"),
		path: func() string { return bin }, runtime: &scanRuntime{},
		scanLogs: func(ctx context.Context) ([]index.SessionRow, scan.Stats, error) {
			stats, err := scanner.Scan(ctx)
			rows, loadErr := ix.ListSessions(ctx, 1000)
			return rows, stats, errors.Join(err, loadErr)
		},
	}}
}

// counted scans and says what a review of lantern would offer.
func (r reviewMachine) counted(t *testing.T) reviewReady {
	t.Helper()
	if done := r.scan(t.Context()); done.err != nil {
		t.Fatal(done.err)
	}
	return r.prepare(t.Context(), r.dir, false)
}

// started writes the folder of the first agent.
func (r reviewMachine) started(t *testing.T, ready reviewReady) string {
	t.Helper()
	if ready.plan == nil || len(ready.agents) == 0 {
		t.Fatalf("nothing is offered: %+v", ready)
	}
	agent := ready.agents[0]
	if err := r.write(t.Context(), ready.plan, review.Start{Agent: agent.provider, Folder: agent.folder, Skill: skills.Review(), Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return agent.folder
}

// answered does the agent's part of a review.
func answered(t *testing.T, folder string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "sessions", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no conversations in %s: %v", folder, err)
	}
	text := "Status: finished\n\n## Read\n\n"
	for _, f := range files {
		text += "- sessions/" + filepath.Base(f) + "\n"
	}
	writeFile(t, filepath.Join(folder, "findings.md"), text+"\n## Findings\n\n### 1. You ask for no push\n\nKind: repeated instruction\nMark: useful\n")
}

func TestAReviewFromTheLogsToItsFindings(t *testing.T) {
	r := newReviewMachine(t)
	done := r.scan(t.Context())
	if done.err != nil || len(done.sessions) != 6 {
		t.Fatalf("scan: %d sessions, %v", len(done.sessions), done.err)
	}
	ready := r.prepare(t.Context(), r.dir, false)
	if ready.reason != "" || len(ready.problems) > 0 || ready.plan == nil || len(ready.plan.Parts) != 6 || ready.plan.Project.Name != "lantern" {
		t.Fatalf("offers %+v", ready)
	}
	// Antigravity is not on the PATH here.
	if len(ready.agents) != 2 || ready.agents[0].provider != model.ProviderClaudeCode || ready.agents[1].provider != model.ProviderCodex || ready.agents[0].folder == ready.agents[1].folder {
		t.Errorf("agents %+v", ready.agents)
	}
	if _, err := os.Stat(r.store.Dir); err == nil {
		t.Error("something was written before a review was asked for")
	}

	folder := r.started(t, ready)
	for _, name := range []string{"SKILL.md", "format.md", "plan.md", "sessions/01-1.md"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Error(err)
		}
	}
	if saved, want := r.finish(t.Context(), []endedAgent{{dir: r.dir, review: folder}}), []reviewSaved{{project: "lantern", open: true}}; !slices.Equal(saved, want) {
		t.Errorf("before the agent has finished: %+v", saved)
	}
	if saved := r.finish(t.Context(), []endedAgent{{dir: r.dir}}); len(saved) != 0 {
		t.Errorf("after another agent: %+v", saved)
	}
	answered(t, folder)
	below := filepath.Join(r.dir, "docs")
	saved := r.finish(t.Context(), []endedAgent{{dir: below}, {dir: filepath.Join(r.base, "gone"), review: folder}, {dir: r.dir, review: folder}})
	if want := []reviewSaved{{project: "lantern", findings: 1}}; !slices.Equal(saved, want) {
		t.Fatalf("finished: %+v", saved)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder is still there")
	}

	again := r.counted(t)
	if again.plan == nil || len(again.plan.Parts) != 0 || again.plan.Last == nil || again.plan.Last.Findings != 1 {
		t.Errorf("right after a review: %+v", again.plan)
	}
	if all := r.prepare(t.Context(), r.dir, true); all.plan == nil || len(all.plan.Parts) != 6 {
		t.Errorf("everything again: %+v", all.plan)
	}
}

func TestTheSheetFinishesWhatIsReady(t *testing.T) {
	r := newReviewMachine(t)
	folder := r.started(t, r.counted(t))
	answered(t, folder)
	ready := r.counted(t)
	if ready.plan == nil || ready.plan.Last == nil || len(ready.plan.Parts) != 0 || len(ready.plan.Open) != 0 || len(ready.problems) != 0 {
		t.Errorf("offers %+v, plan %+v", ready, ready.plan)
	}
}

// runs makes it look as if an agent that Trailmark opened has a folder,
// until end is called.
func (r reviewMachine) runs(t *testing.T, folder string) (file string, end func()) {
	t.Helper()
	args, err := review.Command(model.ProviderClaudeCode, folder)
	if err != nil {
		t.Fatal(err)
	}
	if file, err = r.launches.Add(launch.Record{Action: continuation.Review, Provider: model.ProviderClaudeCode, Program: "/bin/claude", Args: args, Dir: r.dir}); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return file, func() { held.Close() }
}

func TestAnAgentThatStaysOpenKeepsItsFolder(t *testing.T) {
	r := newReviewMachine(t)
	folder := r.started(t, r.counted(t))
	file, end := r.runs(t, folder)
	answered(t, folder)
	there := func() bool { _, err := os.Stat(folder); return err == nil }
	if ready := r.counted(t); ready.plan.Last == nil || len(ready.plan.Parts) != 0 || len(ready.plan.Open) != 0 || !there() {
		t.Errorf("while it runs: plan %+v, the folder is there: %v", ready.plan, there())
	}
	if saved := r.finish(t.Context(), []endedAgent{{dir: r.dir}}); len(saved) != 0 || !there() {
		t.Errorf("after another agent: %+v, the folder is there: %v", saved, there())
	}
	end()
	launches := r.launches
	r.launches.Dir = file // what runs cannot be read
	if r.finish(t.Context(), []endedAgent{{dir: r.dir}}); !there() {
		t.Error("the folder was deleted without knowing what runs")
	}
	r.launches = launches
	if saved, want := r.finish(t.Context(), []endedAgent{{dir: r.dir, review: folder}}), []reviewSaved{{project: "lantern", findings: 1}}; !slices.Equal(saved, want) || there() {
		t.Errorf("at its end: %+v, the folder is there: %v", saved, there())
	}
}

func TestAFolderIsWrittenOnceAndNotAfterItsReview(t *testing.T) {
	r := newReviewMachine(t)
	ready := r.counted(t)
	folder := r.started(t, ready)
	writeFile(t, filepath.Join(folder, "findings.md"), "Status: open\n")
	r.started(t, ready) // copied, then opened
	if got, err := os.ReadFile(filepath.Join(folder, "findings.md")); err != nil || string(got) != "Status: open\n" {
		t.Errorf("the folder was written again: %q, %v", got, err)
	}
	answered(t, folder)
	r.finish(t.Context(), []endedAgent{{dir: r.dir}})
	start := review.Start{Agent: ready.agents[0].provider, Folder: folder, Skill: skills.Review(), Now: time.Now()}
	if err := r.write(t.Context(), ready.plan, start); !errors.Is(err, review.ErrChanged) {
		t.Errorf("a command for a folder that is gone: %v", err)
	}
}

func TestAReviewThatCannotBeSavedStopsNoOther(t *testing.T) {
	r := newReviewMachine(t)
	folder := r.started(t, r.counted(t))
	if err := os.Mkdir(filepath.Join(folder, "findings.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	ready := r.counted(t)
	if ready.reason != "" || ready.plan == nil || len(ready.plan.Open) != 1 || len(ready.problems) != 1 || !strings.Contains(ready.problems[0], "Finishing a review failed: ") {
		t.Errorf("offers %+v", ready)
	}
	if saved := r.finish(t.Context(), []endedAgent{{dir: r.dir, review: folder}}); len(saved) != 1 || saved[0].err == nil {
		t.Errorf("finished: %+v", saved)
	}
}

func TestReasonsAgainstAReview(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, r *reviewMachine)
		want   string
	}{
		"no harness": {func(t *testing.T, r *reviewMachine) { r.path = func() string { return "/nowhere" } },
			"No review can be started: none of claude, codex and agy was found on the PATH."},
		"the folder is gone": {func(t *testing.T, r *reviewMachine) { r.dir = filepath.Join(r.base, "gone") },
			"The recorded directory no longer exists: "},
		"no folder": {func(t *testing.T, r *reviewMachine) { r.dir = "" }, "No working directory was recorded"},
		"inside the project": {func(t *testing.T, r *reviewMachine) { r.store.Dir = filepath.Join(r.dir, "data-reviews") },
			"No review can be started: the reviews would be stored inside the project. Set TRAILMARK_DATA_DIR to a folder outside it."},
		"an unsafe path": {func(t *testing.T, r *reviewMachine) { r.store.Dir = filepath.Join(r.base, "re\tviews") },
			"The path of the reviews contains control or text-direction characters, so no command is prepared."},
		"a newer version": {func(t *testing.T, r *reviewMachine) {
			folder := r.started(t, r.counted(t))
			files, _ := filepath.Glob(filepath.Join(r.store.Dir, "projects", "*", filepath.Base(folder)+".json"))
			writeFile(t, files[0], `{"version": 99}`)
		}, "No review can be started: the reviews of this project were written by a newer version of Trailmark."},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReviewMachine(t)
			c.change(t, &r)
			if ready := r.prepare(t.Context(), r.dir, false); !strings.Contains(ready.reason, c.want) || ready.plan != nil {
				t.Errorf("reason %q, want %q", ready.reason, c.want)
			}
		})
	}
}

func TestTheScanOfAReviewSaysWhatFailed(t *testing.T) {
	r := newReviewMachine(t)
	real := r.scanLogs
	r.scanLogs = func(context.Context) ([]index.SessionRow, scan.Stats, error) {
		return nil, scan.Stats{}, errors.New("disk full")
	}
	if done := r.scan(t.Context()); done.err == nil || done.err.Error() != "the logs could not be read: disk full" {
		t.Errorf("a scan that fails: %v", done.err)
	}
	r.scanLogs = real
	writeFile(t, filepath.Join(r.base, "config", "config.json"), "{")
	if done := r.scan(t.Context()); done.err == nil || !strings.HasPrefix(done.err.Error(), "the settings could not be loaded: ") {
		t.Errorf("settings that cannot be read: %v", done.err)
	}
}

func TestExcludedProjectsAreNotReviewed(t *testing.T) {
	r := newReviewMachine(t)
	if ready := r.counted(t); len(ready.plan.Parts) != 6 {
		t.Fatalf("offers %+v", ready.plan)
	}
	// Another window excludes the project.
	other, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Update(func(c *config.Config) error { c.AddExclusion(r.dir); return nil }); err != nil {
		t.Fatal(err)
	}
	if ready := r.counted(t); len(ready.plan.Parts) != 0 {
		t.Errorf("%d sessions of an excluded project", len(ready.plan.Parts))
	}
}

func TestOldFoldersAreDeleted(t *testing.T) {
	r := newReviewMachine(t)
	ready := r.counted(t)
	folder := r.started(t, ready)
	age := func() {
		old := time.Now().Add(-15 * 24 * time.Hour)
		if err := filepath.WalkDir(folder, func(path string, _ os.DirEntry, err error) error {
			return errors.Join(err, os.Chtimes(path, old, old))
		}); err != nil {
			t.Fatal(err)
		}
	}
	r.prune()
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("a new folder was deleted")
	}

	// An agent that Trailmark opened still runs in it.
	file, end := r.runs(t, folder)
	age()
	r.prune()
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("the folder of a running agent was deleted")
	}
	end()

	// Without the launch files, one may still run.
	launches := r.launches
	r.launches.Dir = file
	if err := r.pruned(); err == nil {
		t.Error("no error without the launch files")
	}
	r.launches = launches
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("a folder was deleted without knowing what runs")
	}
	r.counted(t) // the sheet does it too
	if _, err := os.Stat(folder); err == nil {
		t.Error("the old folder is still there")
	}
}

func TestNoReviewAfterTheEnd(t *testing.T) {
	r := newReviewMachine(t)
	ready := r.counted(t)
	r.runtime.close(func() {})
	if late := r.prepare(t.Context(), r.dir, false); late.plan != nil || late.reason == "" {
		t.Errorf("prepared after the end: %+v", late)
	}
	if err := r.write(t.Context(), ready.plan, review.Start{Agent: ready.agents[0].provider, Skill: skills.Review(), Now: time.Now()}); !errors.Is(err, context.Canceled) {
		t.Errorf("written after the end: %v", err)
	}
	if saved := r.finish(t.Context(), []endedAgent{{dir: r.dir}}); len(saved) != 0 {
		t.Errorf("finished after the end: %+v", saved)
	}
	r.prune()
	if entries, _ := os.ReadDir(r.store.Dir); slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == "open" }) {
		t.Error("a folder was made after the end")
	}
}
