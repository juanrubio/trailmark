package review

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
)

// harnesses write the same conversation as each harness records it.
var harnesses = map[string]func(w *world, id, cwd string, lines ...say) string{
	"claude": (*world).claude, "codex": (*world).codex, "agy": (*world).agy,
}

func TestAReviewStartsWhereTheLastOneEnded(t *testing.T) {
	for name, write := range harnesses {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := w.repository("lantern")
			first := []say{typed("Add a lamp"), answer("Added."), call("go test"), result("ok"), answer("It works.")}
			write(w, "s1", dir, first...)
			plan := w.plan(dir)
			wantParts(t, "first review", plan, "s1:1-5")
			w.finish(dir, w.start(plan), "")

			plan = w.plan(dir)
			wantParts(t, "nothing new", plan, "")
			if plan.Last == nil || plan.Last.Findings != 0 || plan.Changed != 0 {
				t.Errorf("last %+v, changed %d", plan.Last, plan.Changed)
			}
			wantParts(t, "everything again", w.planOf(dir, Options{All: true}), "s1:1-5")

			// The session went on, and there is a new one.
			w.line = w.line.Add(-5 * 60e9)
			write(w, "s1", dir, append(first, typed("Now a switch"), answer("Done."))...)
			write(w, "s2", dir, typed("Paint it"), answer("Painted."))
			plan = w.plan(dir)
			wantParts(t, "went on", plan, "s1:6-7 s2:1-2")
			folder := w.start(plan)
			text := read(t, folder, "sessions", "01-1.md")
			for _, want := range []string{"[2] Agent, before", "[5] Agent, before", "It works.", "[6] User", "Now a switch"} {
				if !strings.Contains(text, want) {
					t.Errorf("no %q in\n%s", want, text)
				}
			}
			if strings.Contains(text, "Add a lamp") {
				t.Errorf("more than the context was repeated:\n%s", text)
			}
		})
	}
}

func TestALogThatWasMovedIsNotReadAgain(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	lines := []say{typed("Add a lamp"), answer("Added.")}
	path := w.claude("s1", dir, lines...)
	w.finish(dir, w.start(w.plan(dir)), "")
	moved := filepath.Join(w.claudeRoot(), "elsewhere", "renamed.jsonl")
	w.mkdir(filepath.Dir(moved))
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	plan := w.plan(dir)
	wantParts(t, "moved", plan, "")
	if plan.Changed != 0 {
		t.Errorf("%d changed", plan.Changed)
	}
	w.claudeAt(moved, "s1", dir, append(lines, typed("More"), answer("Yes."))...)
	wantParts(t, "moved and went on", w.plan(dir), "s1:3-4")
}

func TestAChangedLogIsReadFromTheStart(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."), typed("Thanks"), answer("Welcome."))
	w.finish(dir, w.start(w.plan(dir)), "")
	w.claude("s1", dir, typed("Add a lamp, please"), answer("Added."), typed("Thanks"), answer("Welcome."), typed("New"), answer("Yes."))
	plan := w.plan(dir)
	wantParts(t, "changed", plan, "s1:1-6")
	if plan.Changed != 1 {
		t.Errorf("%d changed, want 1", plan.Changed)
	}
	w.finish(dir, w.start(plan), "")
	wantParts(t, "after reading it again", w.plan(dir), "")
	// A shorter log takes the place of a longer one: the old mark
	// reaches further, but is not valid.
	w.claude("s1", dir, typed("Other"), answer("Fine."))
	plan = w.plan(dir)
	wantParts(t, "replaced by a shorter one", plan, "s1:1-2")
	w.finish(dir, w.start(plan), "")
	plan = w.plan(dir)
	wantParts(t, "the shorter one was read", plan, "")
	if plan.Changed != 0 {
		t.Errorf("%d changed after reading", plan.Changed)
	}
}

func TestACopiedStartIsReadOnce(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	start := []say{typed("Add a lamp"), answer("Added."), typed("Test it"), answer("It works.")}
	w.claude("original", dir, append(start, typed("Continue"), answer("Original end."))...)
	w.claude("fork", dir, append(start, typed("Continue"), answer("Fork end."))...)
	plan := w.plan(dir)
	// The later one is read whole. "Continue" was typed twice, so it is
	// not part of what was copied.
	wantParts(t, "two copies", plan, "original:5-6 fork:1-6")
	folder := w.start(plan)
	if text := read(t, folder, "sessions", "01-1.md"); !strings.Contains(text, "Messages 1 to 4 are the same as in session 2") || strings.Contains(text, "Add a lamp") {
		t.Errorf("the copied start:\n%s", text)
	}
	// Only the end of the original was read: its start is known from the
	// fork, whose file was not read. Nothing may count as read.
	w.finish(dir, folder, "", "sessions/01-1.md")
	wantParts(t, "the file with the start was not read", w.plan(dir), "original:5-6 fork:1-6")
	w.finish(dir, w.start(w.plan(dir)), "")
	wantParts(t, "both read", w.plan(dir), "")

	w.claude("late", dir, append(start, typed("Another way"), answer("Late end."))...)
	wantParts(t, "a fork of what was read", w.plan(dir), "late:5-6")
}

func TestTheSameRequestTwiceIsNotACopy(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.codex("s1", dir, reviewtest.Developer("Rules"), typed("<environment_context>x</environment_context>"), typed("Read the handoff and continue"), answer("Lamp is next."))
	w.codex("s2", dir, reviewtest.Developer("Rules"), typed("<environment_context>x</environment_context>"), typed("Read the handoff and continue"), answer("Switch is next."))
	wantParts(t, "the same start", w.plan(dir), "s1:1-4 s2:1-4")
	w.finish(dir, w.start(w.plan(dir)), "")
	w.codex("s3", dir, reviewtest.Developer("Rules"), typed("<environment_context>x</environment_context>"), typed("Read the handoff and continue"), answer("Paint is next."))
	wantParts(t, "once more", w.plan(dir), "s3:1-4")
}

func TestTwoLogsWithTheSameID(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("One"), answer("First."))
	w.finish(dir, w.start(w.plan(dir)), "")
	w.claudeAt(filepath.Join(w.claudeRoot(), "other", "s1.jsonl"), "s1", dir, typed("Two"), answer("Second."))
	plan := w.plan(dir)
	wantParts(t, "another log with that ID", plan, "s1:1-2")
	if plan.Changed != 0 {
		t.Error("a second log is not a changed one")
	}
	w.finish(dir, w.start(plan), "")
	wantParts(t, "both read", w.plan(dir), "")
}

// Records without an ID or a time, and several messages on one line.
func TestMessagesWithoutIDOrTime(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	path := filepath.Join(w.claudeRoot(), "work", "s1.jsonl")
	line := `{"type":"assistant","cwd":"` + dir + `","message":{"role":"assistant","content":[{"type":"text","text":"One."},{"type":"tool_use","name":"Bash"},{"type":"text","text":"Two."}]}}` + "\n"
	w.write(path, `{"type":"user","cwd":"`+dir+`","message":{"role":"user","content":"Go"}}`+"\n"+line)
	plan := w.plan(dir)
	wantParts(t, "no ID", plan, ":1-4")
	w.finish(dir, w.start(plan), "")
	wantParts(t, "read", w.plan(dir), "")
	w.write(path, read(t, path)+line)
	wantParts(t, "went on", w.plan(dir), ":5-7")
}

func TestAFileInTheMiddleThatWasNotRead(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	long := strings.Repeat("a long answer goes on and on. ", 700) // about 5,000 tokens
	w.claude("s1", dir, typed("One"), answer(long), answer(long), answer(long), answer(long), answer(long), answer(long))
	plan := w.plan(dir)
	if n := plan.Parts[0].Files(); n != 6 {
		t.Fatalf("%d files, want 6", n)
	}
	w.finish(dir, w.start(plan), "", "sessions/01-1.md", "sessions/01-2.md", "sessions/01-4.md")
	wantParts(t, "goes on at the first file that was not read", w.plan(dir), "s1:4-7")
}

func TestALogThatChangesDuringTheReview(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	lines := []say{typed("Add a lamp"), answer("Added.")}
	w.claude("s1", dir, lines...)
	folder := w.start(w.plan(dir))
	w.claude("s1", dir, append(lines, typed("Meanwhile"), answer("Yes."))...)
	w.scan()
	w.finish(dir, folder, "")
	wantParts(t, "what came during the review", w.plan(dir), "s1:3-4")

	// Counted, but no longer there when the folder is written.
	plan := w.plan(dir)
	w.claude("s1", dir, typed("All new"), answer("Yes."))
	w.scan()
	if _, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderCodex, Skill: skill, Now: w.now}); err != ErrChanged {
		t.Errorf("wrote something else than what was counted: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(w.store.Dir, "open")); len(left) != 0 {
		t.Errorf("%d folders are left", len(left))
	}
}

func TestReviewsThatOverlap(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	lines := []say{typed("Add a lamp"), answer("Added.")}
	w.claude("s1", dir, lines...)
	short := w.start(w.plan(dir))
	w.claude("s1", dir, append(lines, typed("Go on"), answer("Yes."))...)
	long := w.start(w.plan(dir))
	w.finish(dir, long, "")
	w.finish(dir, short, "") // ends last, reaches less far
	wantParts(t, "the longer one counts", w.plan(dir), "")
}

func TestReviewsAreNotReviewed(t *testing.T) {
	for name, write := range harnesses {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := w.repository("lantern")
			w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
			folder := w.start(w.plan(dir))
			talk := []say{typed(Message(folder)), answer("Five findings."), typed("1 useful"), answer("Saved.")}
			write(w, "review", dir, talk...)
			wantParts(t, "a review that is running", w.plan(dir), "s1:1-2")
			if open := w.plan(dir).Open; len(open) != 1 || open[0].Folder != folder {
				t.Errorf("open reviews %+v", open)
			}
			w.scan()
			w.finish(dir, folder, "")
			plan := w.plan(dir)
			wantParts(t, "a finished one", plan, "")
			if len(plan.Open) != 0 {
				t.Errorf("open reviews %+v", plan.Open)
			}
			write(w, "review", dir, append(talk, typed("Now write it down"), answer("Written."))...)
			wantParts(t, "going on in it", w.plan(dir), "review:5-6")
			// Only naming a review does not make a conversation one.
			write(w, "talk", dir, typed("What is "+Message(folder)), answer("A review."))
			wantParts(t, "talking about it", w.plan(dir), "review:5-6 talk:1-2")
		})
	}
}

func TestWhichSessionsAreOfAProject(t *testing.T) {
	w := newWorld(t)
	app := w.repository("app")
	tree := w.worktree(app, "app-feature")
	sub := filepath.Join(app, "services", "api")
	module := filepath.Join(app, "vendor", "lib")
	w.mkdir(sub, module)
	w.gitDir(filepath.Join(app, ".git", "modules", "lib"))
	w.write(filepath.Join(module, ".git"), "gitdir: ../../.git/modules/lib\n")
	clone := w.repository(filepath.Join("clone", "app"))
	similar := filepath.Join(w.base, "app-notes")
	plain := filepath.Join(w.base, "plain")
	inside := filepath.Join(plain, "other")
	w.mkdir(similar, inside)
	for id, cwd := range map[string]string{
		"top": app, "sub": sub, "tree": tree, "module": module, "clone": clone, "similar": similar,
		"plain": plain, "inside": inside, "home": w.home, "base": w.base, "gone": filepath.Join(app, "removed"), "relative": "app",
	} {
		w.line = w.line.Add(60e9)
		w.claude(id, cwd, typed("Go "+id), answer("Yes."))
	}
	// A run of a subagent belongs to the session that started it.
	w.claudeAt(filepath.Join(w.claudeRoot(), "work", "top", "subagents", "agent-1.jsonl"), "top", app, typed("Look"), answer("Found."))
	w.scan()
	ids := func(cwd string) map[string]bool {
		out := map[string]bool{}
		for _, part := range w.planOf(cwd, Options{}).Parts {
			out[part.Session.ID] = true
		}
		return out
	}
	for _, c := range []struct{ cwd, want string }{
		{app, "sub top tree"}, {tree, "sub top tree"}, {sub, "sub top tree"}, {module, "module"}, {clone, "clone"},
		{similar, "similar"}, {plain, "plain"}, {inside, "inside"}, {w.home, "home"},
	} {
		got := ids(c.cwd)
		for _, id := range strings.Fields(c.want) {
			if !got[id] {
				t.Errorf("%s: no session %s", c.cwd, id)
			}
		}
		if len(got) != len(strings.Fields(c.want)) {
			t.Errorf("%s: sessions %v, want %s", c.cwd, got, c.want)
		}
	}
	if n := w.planOf(app, Options{}).Subagents; n != 1 {
		t.Errorf("%d runs of subagents, want 1", n)
	}
	one, two := w.project(app), w.project(tree)
	if one.Key != two.Key || one.Name != "app" || two.Name != "app" || one.Dir != app || two.Dir != tree || w.project(sub).Dir != app {
		t.Errorf("worktrees are one project: %+v %+v", one, two)
	}
	if w.project(clone).Key == one.Key || w.project(module).Key == one.Key || w.project(plain).Key == w.project(inside).Key {
		t.Error("other projects have the same key")
	}
	for _, name := range []string{one.Key, w.project(plain).Key} {
		if strings.Contains(name, "app") || strings.Contains(name, "plain") || len(name) != 32 {
			t.Errorf("key %q", name)
		}
	}
	// A review of either worktree is the same review.
	w.finish(app, w.start(w.planOf(tree, Options{})), "")
	wantParts(t, "read from the worktree", w.planOf(app, Options{}), "")
}

func TestWhereNoReviewIsOffered(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	for _, cwd := range []string{"", "app", filepath.Join(dir, "removed"), dir + "/../app", dir + "/\u202eapp"} {
		if p, err := ProjectAt(cwd, w.home); err == nil {
			t.Errorf("%q: %+v", cwd, p)
		}
	}
	tree := w.worktree(dir, "app-feature")
	link := filepath.Join(w.base, "link")
	if err := os.Symlink(filepath.Join(tree, "docs"), link); err != nil {
		t.Fatal(err)
	}
	w.mkdir(filepath.Join(tree, "docs"))
	plain := filepath.Join(w.base, "plain")
	w.mkdir(plain)
	for _, c := range []struct {
		reviews, cwd string
		inside       bool
	}{
		{filepath.Join(dir, "data-reviews"), dir, true},
		{filepath.Join(dir, "not", "yet", "there"), dir, true},
		{filepath.Join(tree, "data-reviews"), dir, true}, // another worktree
		{filepath.Join(link, "data-reviews"), dir, true},
		{filepath.Join(w.base, "app-data"), dir, false},
		{filepath.Join(plain, "data-reviews"), plain, true},
		{filepath.Join(plain, "data-reviews"), dir, false},
		// The home folder is not the project of what lies in it.
		{w.store.Dir, w.home, false},
	} {
		if got := (Store{Dir: c.reviews}).Inside(w.project(c.cwd)); got != c.inside {
			t.Errorf("reviews in %s, project %s: inside %v", c.reviews, c.cwd, got)
		}
	}
	// Unless it is a repository: its commits would take the reviews.
	w.gitDir(filepath.Join(w.home, ".git"))
	if !w.store.Inside(w.project(w.home)) {
		t.Error("reviews in a home folder that is a repository")
	}
}

func TestLocationIsBesideTheData(t *testing.T) {
	t.Setenv("TRAILMARK_DATA_DIR", "/somewhere/trailmark/")
	if s, err := Location(); err != nil || s.Dir != "/somewhere/trailmark-reviews" {
		t.Errorf("%+v %v", s, err)
	}
	t.Setenv("TRAILMARK_DATA_DIR", "relative")
	wd, _ := os.Getwd()
	if s, err := Location(); err != nil || config.Canonical(s.Dir) != config.Canonical(filepath.Join(wd, "relative-reviews")) {
		t.Errorf("%+v %v", s, err)
	}
}
