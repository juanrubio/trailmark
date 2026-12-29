package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// used returns a review whose agent has saved its findings and still runs.
func used(w *world, dir string) (folder string, change func(findings string), finishAll func(running bool) []Result) {
	folder = w.start(w.plan(dir))
	minute := time.Date(2026, 12, 28, 11, 0, 0, 0, time.Local)
	change = func(findings string) {
		w.t.Helper()
		path := filepath.Join(folder, "findings.md")
		w.write(path, "Status: finished\n## Read\n- sessions/01-1.md\n- sessions/02-1.md\n## Findings\n"+findings)
		minute = minute.Add(time.Minute)
		if err := os.Chtimes(path, minute, minute); err != nil {
			w.t.Fatal(err)
		}
	}
	finishAll = func(running bool) []Result {
		w.t.Helper()
		results, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, func(f string) bool { return running && f == folder })
		if err != nil {
			w.t.Fatal(err)
		}
		return results
	}
	change(twoFindings)
	return folder, change, finishAll
}

func TestAFolderInUseIsSavedAndStays(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder, change, finishAll := used(w, dir)
	there := func() bool { _, err := os.Stat(folder); return err == nil }

	results := finishAll(true)
	if len(results) != 1 || results[0].Findings != 2 || !there() {
		t.Fatalf("%+v, the folder is there: %v", results, there())
	}
	plan := w.plan(dir)
	wantParts(t, "saved", plan, "")
	if len(plan.Open) != 0 || plan.Last == nil || plan.Last.Findings != 2 {
		t.Errorf("open %+v, last %+v", plan.Open, plan.Last)
	}
	w.now = w.now.Add(24 * time.Hour)
	if again := finishAll(true); len(again) != 0 || !there() {
		t.Errorf("the second time: %+v, the folder is there: %v", again, there())
	}
	if last := w.plan(dir).Last; !last.Date.Equal(plan.Last.Date) {
		t.Errorf("the date of the review moved to %s", last.Date)
	}

	// The user marks one more, and the agent writes it down.
	change("### 3. One more\nMark: useful\nSource: 1 [1] \"no push\"\n\n" + twoFindings)
	if again := finishAll(true); len(again) != 0 || !there() {
		t.Errorf("after a change: %+v, the folder is there: %v", again, there())
	}
	if last := w.plan(dir).Last; last.Findings != 3 || !strings.Contains(read(t, last.File), "### 3. One more") {
		t.Errorf("the change is not saved: %+v", last)
	}

	// What it leaves half done does not count.
	w.write(filepath.Join(folder, "findings.md"), "Status: open\n")
	finishAll(true)
	if last := w.plan(dir).Last; last.Findings != 3 || !strings.Contains(read(t, last.File), "### 3. One more") {
		t.Errorf("the findings are lost: %+v", last)
	}

	finishAll(false)
	if there() {
		t.Error("the folder stays after its agent has ended")
	}
	if got := len(w.plan(dir).findings); got != 3 {
		t.Errorf("%d earlier findings", got)
	}
}

func TestALastChangeIsSavedWhenTheAgentEnds(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder, change, finishAll := used(w, dir)
	finishAll(true)

	// A later review is the last one, whatever happens to the first.
	w.claude("s3", dir, typed("More"), answer("Yes."))
	w.finish(dir, w.start(w.plan(dir)), "")
	change("### 1. Another\nSource: 1 [1] \"no push\"\n")
	finishAll(false)
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder is still there")
	}
	result, err := w.store.Result(w.project(dir), folder)
	if err != nil || result.Findings != 1 || !strings.Contains(read(t, result.File), "### 1. Another") {
		t.Errorf("%+v, %v", result, err)
	}
	if last := w.plan(dir).Last; last.Findings != 0 || last.File == result.File {
		t.Errorf("the last review is %+v", last)
	}
}

func TestTheResultOfOneReview(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	if _, err := w.store.Result(w.project(dir), folder); !errors.Is(err, ErrOpen) {
		t.Errorf("before the end: %v", err)
	}
	want := w.finish(dir, folder, twoFindings)
	if got, err := w.store.Result(w.project(dir), folder); err != nil || got != want {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
	if _, err := w.store.Result(w.project(dir), filepath.Join(w.store.openDir(), "..", "x")); err == nil {
		t.Error("a result of no review")
	}
}

func TestOldFoldersOfSavedReviewsAreDeleted(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder, _, finishAll := used(w, dir)
	prune := func(days int) bool {
		if err := w.store.Prune(w.now.Add(time.Duration(days)*24*time.Hour), nil); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(folder)
		return err == nil
	}
	old := func() {
		filepath.WalkDir(folder, func(path string, _ os.DirEntry, _ error) error { return os.Chtimes(path, w.now, w.now) })
	}
	old()
	if !prune(15) {
		t.Fatal("findings that are not saved were deleted")
	}
	finishAll(true)
	if !prune(13) {
		t.Error("deleted before the user had time to open the sheet")
	}
	if prune(15) {
		t.Error("the text of the sessions stays for ever")
	}
}
