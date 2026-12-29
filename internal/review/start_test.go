package review

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/juanrubio/trailmark/internal/model"
)

func TestAReviewGetsTheFolderThatWasShown(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	plan := w.plan(dir)
	write := func(folder string) (string, error) {
		return w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderClaudeCode, Skill: skill, Now: w.now, Folder: folder})
	}
	folder, err := w.store.NewFolder()
	if err != nil {
		t.Fatal(err)
	}
	if other, _ := w.store.NewFolder(); other == folder {
		t.Error("two reviews get the same folder")
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder is there before it is needed")
	}
	if got, err := write(folder); err != nil || got != folder {
		t.Fatalf("written to %q, %v, want %q", got, err, folder)
	}

	// A folder is never used twice, and the first review stays whole.
	w.write(filepath.Join(folder, "findings.md"), "Status: open\n")
	if _, err := write(folder); !errors.Is(err, fs.ErrExist) {
		t.Errorf("written again: %v", err)
	}
	if got := read(t, folder, "findings.md"); got != "Status: open\n" {
		t.Errorf("the findings are now %q", got)
	}
	if result := w.finish(dir, folder, twoFindings); result.Findings != 2 {
		t.Errorf("the first review cannot be finished: %+v", result)
	}
	if _, err := write(folder); !errors.Is(err, fs.ErrExist) {
		t.Errorf("the folder of a finished review was used again: %v", err)
	}

	for _, other := range []string{w.base, filepath.Join(w.store.openDir(), "x"), filepath.Join(w.store.openDir(), "..", filepath.Base(folder)), "relative"} {
		if _, err := write(other); err == nil {
			t.Errorf("a review was written to %q", other)
		}
	}
}

func TestThePlanSaysWhereTheLastFindingsAre(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	plan := w.plan(dir)
	if plan.Last != nil {
		t.Errorf("a last review before the first: %+v", plan.Last)
	}
	result := w.finish(dir, w.start(plan), twoFindings)
	last := w.plan(dir).Last
	if last == nil || last.File != result.File || last.Findings != 2 {
		t.Errorf("last review %+v, want the findings in %s", last, result.File)
	}
}

func TestEveryAgentHasACommand(t *testing.T) {
	want := []model.Provider{model.ProviderClaudeCode, model.ProviderCodex, model.ProviderAgy}
	if !slices.Equal(Agents(), want) {
		t.Errorf("agents %v, want %v", Agents(), want)
	}
	for _, agent := range Agents() {
		if args, err := Command(agent, "/reviews/open/1"); err != nil || len(args) == 0 {
			t.Errorf("%s: %v, %v", agent, args, err)
		}
	}
}
