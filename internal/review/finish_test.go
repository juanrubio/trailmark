package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

const twoFindings = `### 1. You asked for "no push yet" twice

Kind: repeated instruction
Mark: useful
Source: 1 [1] "no push   yet"
Source: 2 [1] "no push yet"
Checked: not in AGENTS.md
Could become: one line in AGENTS.md

### 2. The lamp is still open

Kind: loose end
Mark: known
Source: 1 [2] "the lamp is later"

## Dropped

- The switch: done since
`

func (w *world) twoSessions(dir string) {
	w.t.Helper()
	w.claude("s1", dir, typed("Add a lamp, no push yet"), answer("Added; the lamp is later."))
	w.codex("s2", dir, typed("Paint it, no push\nyet"), answer("Painted."))
}

func TestFinishing(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	project, review := w.project(dir), filepath.Base(folder)
	finish := func() (Result, error) {
		return w.store.Finish(context.Background(), w.ix, project, review, w.now, nil)
	}
	if _, err := finish(); !errors.Is(err, ErrOpen) {
		t.Errorf("without findings: %v", err)
	}
	w.write(filepath.Join(folder, "findings.md"), "Status: open\n")
	if _, err := finish(); !errors.Is(err, ErrOpen) {
		t.Errorf("an open one: %v", err)
	}
	wantParts(t, "nothing counts as read yet", w.plan(dir), "s1:1-2 s2:1-2")

	result := w.finish(dir, folder, twoFindings)
	if result.Findings != 2 || result.NotFound != 0 || result.Unread != 0 {
		t.Errorf("result %+v", result)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder is still there")
	}
	saved := read(t, result.File)
	if filepath.Base(result.File) != "2026-12-28-"+review+".md" {
		t.Errorf("file %s", result.File)
	}
	for _, want := range []string{"lantern", dir, "Claude Code", "s1", "Codex", "s2", `You asked for "no push yet" twice`, "Mark: useful", "The switch: done since"} {
		if !strings.Contains(saved, want) {
			t.Errorf("no %q in\n%s", want, saved)
		}
	}
	again, err := finish()
	if err != nil || again != result {
		t.Errorf("finishing twice: %+v, %v", again, err)
	}
	plan := w.plan(dir)
	if plan.Last == nil || plan.Last.Findings != 2 || plan.Last.Agent != model.ProviderClaudeCode || !plan.Last.Date.Equal(w.now) {
		t.Errorf("last %+v", plan.Last)
	}
}

func TestQuotesAreChecked(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	result := w.finish(dir, folder, `### Right
Source: 1 [1] "Add a lamp, … push yet"
### Changed
- **Source:** 1 [1] "Add a lamp, never push"
### From another message
Source: 1 [2] "no push yet"
### No such message
Source: 1 [9] "no push yet"
### No such session
Source: 7 [1] "no push yet"
### No quote
Source: 1 [1]
`)
	if result.Findings != 6 || result.NotFound != 5 {
		t.Errorf("result %+v", result)
	}
	for _, line := range strings.Split(read(t, result.File), "\n") {
		if strings.Contains(line, "Source:") && strings.Contains(line, "quote not found") == strings.Contains(line, "…") {
			t.Errorf("line %q", line)
		}
	}
}

func TestAQuoteOfASessionThatIsGone(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	w.cfg.Roots = append([]config.Root{}, w.cfg.Roots[0], w.cfg.Roots[2])
	w.scan()
	result := w.finish(dir, folder, twoFindings)
	saved := read(t, result.File)
	if result.NotFound != 0 || strings.Contains(saved, "quote not found") || !strings.Contains(saved, `"no push yet" (quote not checked)`) {
		t.Errorf("%+v\n%s", result, saved)
	}
}

func TestAMarkOnlyComesFromTheRecord(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	// Files that are not of this review, or not there, count for nothing.
	w.write(filepath.Join(folder, "sessions", "03-1.md"), "made by the agent")
	os.Remove(filepath.Join(folder, "sessions", "01-1.md"))
	result := w.finish(dir, folder, "", "sessions/03-1.md", "../../etc/passwd", "`sessions/02-1.md` (all)", "sessions/2-1.md")
	if result.Unread != 1 {
		t.Errorf("result %+v", result)
	}
	wantParts(t, "only what was read", w.plan(dir), "s1:1-2")
}

func TestBrokenFindings(t *testing.T) {
	for name, text := range map[string]string{
		"nothing but the status": "Status: finished",
		"other marks":            "# Findings\r\n\r\n- **Status**: Finished.\r\n\r\n**Read**\r\n",
		"no headings":            "status: finished\n" + strings.Repeat("free text\n", 10),
		"not UTF-8":              "Status: finished\n## Findings\n### a\xff\xfe\nSource: 1 [99999999999999999999] \"x\"\nSource: x\nSource:\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := w.repository("lantern")
			w.twoSessions(dir)
			folder := w.start(w.plan(dir))
			w.write(filepath.Join(folder, "findings.md"), text)
			result, err := w.store.Finish(context.Background(), w.ix, w.project(dir), filepath.Base(folder), w.now, nil)
			if err != nil {
				t.Fatal(err)
			}
			if saved := read(t, result.File); !strings.Contains(strings.ToLower(saved), "status") {
				t.Errorf("the text was not saved:\n%s", saved)
			}
			wantParts(t, "nothing was read", w.plan(dir), "s1:1-2 s2:1-2")
		})
	}
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	secret := filepath.Join(w.base, "secret")
	w.write(secret, "Status: finished\n")
	if err := os.Symlink(secret, filepath.Join(folder, "findings.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Finish(context.Background(), w.ix, w.project(dir), filepath.Base(folder), w.now, nil); err == nil {
		t.Error("findings outside the folder were read")
	}
	for _, name := range []string{"", ".", "..", "../projects", strings.Repeat("A", 32), strings.Repeat("a", 32)} {
		if _, err := w.store.Finish(context.Background(), w.ix, w.project(dir), name, w.now, nil); err == nil {
			t.Errorf("finished %q", name)
		}
	}
}

func TestEarlierFindings(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	w.finish(dir, w.start(w.plan(dir)), twoFindings)
	w.claude("s3", dir, typed("More"), answer("Yes."))
	text := read(t, w.start(w.plan(dir)), "plan.md")
	for _, want := range []string{`You asked for "no push yet" twice`, "one line in AGENTS.md", "The lamp is still open"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "the lamp is later") {
		t.Error("a finding that was not useful has its text")
	}
	// The first finding is also from s2, which is now excluded.
	w.cfg.Roots = append([]config.Root{}, w.cfg.Roots[0], w.cfg.Roots[2])
	plan := w.plan(dir)
	if plan.Earlier != 1 {
		t.Errorf("%d earlier findings", plan.Earlier)
	}
	text = read(t, w.start(plan), "plan.md")
	if strings.Contains(text, "no push yet") || !strings.Contains(text, "The lamp is still open") {
		t.Errorf("an excluded session came back:\n%s", text)
	}
}

// The user's language decides how a session is named, so every number
// that is one of a session counts.
func TestAFindingThatNamesAnExcludedSessionStaysAway(t *testing.T) {
	for text, want := range map[string]int{
		"In session 2 the lamp was moved.":     0,
		"Vergleiche Sitzung 2 und 1.":          0,
		"See 2 [1].":                           0,
		"There are 12 lamps since 2 Dec 2026.": 0, // rather once too often
		"There are 12 lamps in 25 rooms.":      1,
	} {
		w := newWorld(t)
		dir := w.repository("lantern")
		w.claude("s1", dir, typed("A lamp"), answer("Yes."))
		w.codex("s2", dir, typed("Another lamp"), answer("Yes."))
		w.finish(dir, w.start(w.plan(dir)), "### Lamps\nMark: useful\nSource: 1 [1] \"A lamp\"\n"+text+"\n")
		if plan := w.plan(dir); plan.Earlier != 1 {
			t.Fatalf("%q: %d earlier findings with both sessions", text, plan.Earlier)
		}
		w.cfg.Roots = append([]config.Root{}, w.cfg.Roots[0], w.cfg.Roots[2])
		if plan := w.plan(dir); plan.Earlier != want {
			t.Errorf("%q: %d earlier findings, want %d", text, plan.Earlier, want)
		}
	}
}

func TestFinishedReviewsAreFoundWhenTheSheetOpens(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	one, two, open := w.start(w.plan(dir)), w.start(w.plan(dir)), w.start(w.plan(dir))
	for _, folder := range []string{one, two} {
		w.write(filepath.Join(folder, "findings.md"), "Status: finished\n## Read\n- sessions/01-1.md\n- sessions/02-1.md\n")
	}
	w.write(filepath.Join(open, "findings.md"), "Status: open\n")
	results, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil)
	if err != nil || len(results) != 2 {
		t.Errorf("%d results, %v", len(results), err)
	}
	plan := w.plan(dir)
	wantParts(t, "read", plan, "")
	if len(plan.Open) != 1 || plan.Open[0].Folder != open {
		t.Errorf("open %+v", plan.Open)
	}
}

func TestANewerVersionIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	w.finish(dir, folder, "")
	path := filepath.Join(w.store.projectDir(w.project(dir).Key), "marks.json")
	w.write(path, `{"version": 2, "sessions": "in another way"}`)
	if _, err := w.store.Plan(context.Background(), w.ix, w.project(dir), Options{}); !errors.Is(err, ErrVersion) {
		t.Errorf("error %v", err)
	}
	w.write(path, `{"version": 1, "sess`)
	if _, err := w.store.Plan(context.Background(), w.ix, w.project(dir), Options{}); err == nil {
		t.Error("damaged marks count as no marks")
	}
}
