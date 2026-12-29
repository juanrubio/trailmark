package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
)

func TestAPureCopyIsNotRead(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	start := []say{typed("Add a lamp"), answer("Added."), typed("Test it"), answer("It works.")}
	w.claude("short", dir, start...)
	w.claude("long", dir, append(start, typed("Go on"), answer("Done."))...)
	plan := w.plan(dir)
	wantParts(t, "a session that is the start of another", plan, "long:1-6")
	w.finish(dir, w.start(plan), "")
	wantParts(t, "afterwards", w.plan(dir), "")
}

func TestAChangedLogIsKnownByItsPathOrID(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	line := func(text string) string {
		return `{"type":"user","cwd":"` + dir + `","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	unnamed := filepath.Join(w.claudeRoot(), "work", "unnamed.jsonl")
	w.write(unnamed, line("One"))
	named := w.claude("s1", dir, typed("Two"), answer("Yes."))
	w.finish(dir, w.start(w.plan(dir)), "")

	w.write(filepath.Join(w.claudeRoot(), "work", "other.jsonl"), line("Three"))
	if plan := w.plan(dir); plan.Changed != 0 {
		t.Errorf("a new log without an ID counts as changed: %d", plan.Changed)
	}
	w.write(unnamed, line("Changed"))
	if plan := w.plan(dir); plan.Changed != 1 {
		t.Errorf("a changed log without an ID: %d changed", plan.Changed)
	}
	// Moved and changed at once.
	if err := os.Remove(named); err != nil {
		t.Fatal(err)
	}
	w.claudeAt(filepath.Join(w.claudeRoot(), "elsewhere", "s1.jsonl"), "s1", dir, typed("Two, changed"), answer("Yes."))
	if plan := w.plan(dir); plan.Changed != 2 {
		t.Errorf("a log that was moved and changed: %d changed", plan.Changed)
	}
}

func TestReadingEverythingAgainKeepsOneMark(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	w.finish(dir, w.start(w.plan(dir)), "")
	w.finish(dir, w.start(w.planOf(dir, Options{All: true})), "")
	marks, err := w.store.readMarks(w.project(dir).Key)
	if err != nil || len(marks.Sessions) != 1 {
		t.Errorf("marks %+v, %v", marks.Sessions, err)
	}
}

func TestAnOutputAtTheEndOfAFile(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	long := strings.Repeat("a long answer goes on and on. ", 650)
	w.claude("s1", dir, typed("Go"), answer(long), answer(long), call("go test"), result("ok"), answer(long[:3000]), call("go vet"), result("fine"))
	w.claudeAt(filepath.Join(w.claudeRoot(), "work", "s1", "subagents", "agent-1.jsonl"), "s1", dir, typed("Look"), answer("Found."))
	folder := w.start(w.plan(dir))
	if got := strings.Join(conversationFiles(t, folder), " "); got != "sessions/01-1.md sessions/01-2.md" {
		t.Fatalf("files %s", got)
	}
	for _, c := range []struct{ file, start, end string }{
		{"01-1.md", "# Session 1, file 1 of 2\n", "\n[5] Output: 2 characters, outputs/01/0005.txt\n"},
		{"01-2.md", "# Session 1, file 2 of 2\n", "\n[8] Output: 4 characters, outputs/01/0008.txt\n"},
	} {
		text := read(t, folder, "sessions", c.file)
		if !strings.HasPrefix(text, c.start) || !strings.HasSuffix(text, c.end) {
			t.Errorf("%s:\n%.300s", c.file, text)
		}
	}
	if got := read(t, folder, "outputs", "01", "0008.txt"); got != "fine\n" {
		t.Errorf("output %q", got)
	}
	if text := read(t, folder, "plan.md"); !strings.Contains(text, "- 1 run of a subagent\n") {
		t.Errorf("plan:\n%s", text)
	}
}

func TestQuotesOfALaterSessionAreChecked(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	got := w.finish(dir, w.start(w.plan(dir)), "### Only from the second\nSource: 2 [1] \"Paint it\"\n")
	if got.Findings != 1 || got.NotFound != 0 {
		t.Errorf("result %+v", got)
	}
}

func TestReviewsAreFinishedInTheirOrder(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	var folders []string
	for range 6 {
		folders = append(folders, w.start(w.plan(dir)))
		w.now = w.now.Add(60e9)
	}
	os.RemoveAll(folders[1]) // deleted by hand: nothing to finish
	for i, folder := range folders {
		if i != 1 {
			w.write(filepath.Join(folder, "findings.md"), "Status: finished\n## Findings\n"+strings.Repeat("### One\n", i))
		}
	}
	results, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil)
	if err != nil || len(results) != 5 {
		t.Fatalf("%d results, %v", len(results), err)
	}
	for i, want := range []int{0, 2, 3, 4, 5} {
		if results[i].Findings != want {
			t.Errorf("result %d has %d findings, want %d", i, results[i].Findings, want)
		}
	}
	if last := w.plan(dir).Last; last.Findings != 5 {
		t.Errorf("last %+v", last)
	}
}

func TestQuotesWithPartsLeftOut(t *testing.T) {
	text := "Add a lamp, no push\nyet, it’s “new”"
	for quote, want := range map[string]bool{
		"… no push yet": true, "Add a lamp ...": true, "Add … push": true, "Add a lamp, [...] yet": true,
		"push … lamp": false, "": false, "…": false, `it's "new"`: true, "add a lamp": false,
	} {
		if quotes(text, quote) != want {
			t.Errorf("quote %q: %v", quote, !want)
		}
	}
}

func TestTheFirstStatusCounts(t *testing.T) {
	if parseFindings("Status: open\n## Candidates\n- old text:\nStatus: finished\n").finished {
		t.Error("a quoted line finished the review")
	}
	if !parseFindings("**Status:** finished\n## Findings\n### One\nStatus: open since May\n").finished {
		t.Error("a line in a finding opened the review again")
	}
}

func TestWhatADeveloperMessageShows(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.codex("s1", dir, reviewtest.Developer("Rules of the harness"), typed("Go"), answer("Yes."))
	text := read(t, w.start(w.plan(dir)), "sessions", "01-1.md")
	if !strings.Contains(text, "\n[1] Inserted: instructions, 20 characters\n") || strings.Contains(text, "Rules") {
		t.Errorf("text:\n%s", text)
	}
}

func TestALongPrivateKeyIsHidden(t *testing.T) {
	body := strings.Repeat("aB3xaB3xaB3xaB3xaB3xaB3xaB3xaB3x\n", 60)
	key := "-----BEGIN PRIV" + "ATE KEY-----\n" + body + "-----END PRIV" + "ATE KEY-----"
	for text, want := range map[string]string{
		"a\n" + key + "\nb\n" + key + "\nc":                            "a\n[hidden]\nb\n[hidden]\nc",
		"cut off\n" + key[:900]:                                        "cut off\n[hidden]",
		`"key": "` + strings.ReplaceAll(key, "\n", `\n`) + `", "b": 1`: `"key": "[hidden]", "b": 1`,
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----":  "-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
	} {
		if got := hide(text); got != want {
			t.Errorf("hide(%.40q…) = %.200q", text, got)
		}
	}
}

func TestEarlierFindingsAreInOrder(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	for _, text := range []string{
		"### Old\nMark: useful\nSource: 1 [1] \"lamp\"\n### Nowhere\nMark: useful\n### Unknown\nSource: 9 [1] \"lamp\"\n",
		"### New B\nMark: Useful.\nSource: 1 [1] \"lamp\"\n### New A\nMark: useful\nSource: 1 [1] \"lamp\"\n",
	} {
		w.finish(dir, w.start(w.everything(dir)), text)
		w.now = w.now.Add(24 * 60 * 60e9)
	}
	var titles []string
	for _, f := range w.everything(dir).findings {
		titles = append(titles, f.Title)
	}
	// Where a finding comes from must be known, to leave out excluded
	// sessions.
	if got := strings.Join(titles, ", "); got != "New A, New B, Old" {
		t.Errorf("earlier findings: %s", got)
	}
}

func (w *world) everything(dir string) *Plan {
	w.scan()
	return w.planOf(dir, Options{All: true})
}

func TestTheLock(t *testing.T) {
	w := newWorld(t)
	release, err := w.store.lock("project")
	if err != nil {
		t.Fatal(err)
	}
	other, err := w.store.lock("other")
	if err != nil {
		t.Fatal("another project is locked too")
	}
	other()
	released := make(chan bool)
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(released)
		release()
	}()
	second, err := w.store.lock("project")
	if err != nil {
		t.Fatal(err)
	}
	defer second()
	select {
	case <-released:
	default:
		t.Error("two hold the lock")
	}
}

func TestWorkAfterTheEndOfAReviewIsNew(t *testing.T) {
	for name, write := range harnesses {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := w.repository("lantern")
			w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
			folder := w.start(w.plan(dir))
			begun := w.line
			talk := []say{typed(Message(folder)), answer("Five findings."), typed("1 useful"), answer("I write it down."), answer("Saved. Shall I add the line?")}
			// The agent sets the review to finished after its fourth
			// message. The user goes on before Trailmark looks.
			write(w, "review", dir, append(talk, typed("Yes, and never push without asking"), answer("Done."))...)
			w.scan()
			file := filepath.Join(folder, "findings.md")
			w.write(file, "Status: finished\n## Read\n- sessions/01-1.md\n")
			at := begun.Add(4*time.Minute + 10*time.Second)
			if err := os.Chtimes(file, at, at); err != nil {
				t.Fatal(err)
			}
			if _, err := w.store.Finish(context.Background(), w.ix, w.project(dir), filepath.Base(folder), w.now, nil); err != nil {
				t.Fatal(err)
			}
			wantParts(t, "what the user typed after the end", w.plan(dir), "review:6-7")
		})
	}
}

func TestOnlyFilesThatWereReadToTheEnd(t *testing.T) {
	for text, want := range map[string]string{
		"## Read\n- sessions/01-1.md\n## Not read\n- sessions/01-2.md\n":            "sessions/01-1.md",
		"## Read\n- sessions/01-1.md\n### Still to read\n- sessions/01-2.md\n":      "sessions/01-1.md",
		"## Read\n- sessions/01-1.md (partially)\n- sessions/01-2.md\n":             "sessions/01-2.md",
		"## Read\n- sessions/01-1.md: couldn't open it\n* `sessions/01-2.md`.\n":    "sessions/01-2.md",
		"## Read\n- sessions/01-1.md (too large, failed)\n- [x] sessions/01-2.md\n": "sessions/01-2.md",
		"## Read\n- sessions/01-1.md - first half only\n- [ ] sessions/01-2.md\n":   "",
		"## Read\n- ~~sessions/01-1.md~~\n- not sessions/01-2.md\n":                 "",
		"## Read\n- sessions/01-1.md (all)\n- ./sessions/01-2.md (complete)\n":      "sessions/01-1.md sessions/01-2.md",
	} {
		if got := strings.Join(parseFindings(text).read, " "); got != want {
			t.Errorf("%q: read %q, want %q", text, got, want)
		}
	}
	if !parseFindings("## Read\n- sessions/01-1.md\nStatus: finished\n").finished {
		t.Error("a status after the list of files is not seen")
	}
}

func TestKeysSideBySideAreHidden(t *testing.T) {
	pem := "-----BEGIN PRIV" + "ATE KEY-----\n" + strings.Repeat("aB3xaB3xaB3xaB3xaB3xaB3xaB3xaB3x\n", 30) + "-----END PRIV" + "ATE KEY-----"
	secrets := []string{"password: §a", "Authorization: Bearer aB3xaB3xaB3xaB3xaB3x", "x --password §a", "DB_PASSWORD = §a", "https://u:§a@host/", pem}
	for _, first := range []string{"API_TOKEN=§i", "private_key: |", "secret: §a"} {
		for _, second := range secrets {
			for gap := range 560 {
				if gap > lead+16 && gap < segment-64 && gap%8 != 0 {
					continue // far from where the text is cut
				}
				text := made(first) + "\n" + strings.Repeat("z", gap) + "\n" + made(second) + "\nthe end"
				got := hide(text)
				if strings.Contains(got, made("§a")) || strings.Contains(got, "aB3xaB3x") {
					t.Errorf("%q, %d characters, %.30q: %.60q is left", first, gap, second, got[len(got)-min(60, len(got)):])
					break
				}
				if !strings.HasSuffix(got, "\nthe end") {
					t.Errorf("%q, %d characters, %.30q: hid too much", first, gap, second)
					break
				}
			}
		}
	}
}

func TestAnAbandonedReviewIsReadInTheEnd(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	folder := w.start(w.plan(dir))
	w.claude("review", dir, typed(Message(folder)), answer("Five findings."), typed("Rewrite the parser"), answer("Done."))
	wantParts(t, "while its folder is there", w.plan(dir), "s1:1-2")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	wantParts(t, "its folder is gone", w.plan(dir), "s1:1-2 review:1-4")
}

func TestEverySourceOfAFindingCounts(t *testing.T) {
	for line, want := range map[string]string{
		`Source: 1 [1] "x", 2 [3] "y"`:            `1.1"x" 2.3"y"`,
		`Sources: 1 [1] "x"; 2 [3] "y, 4 [4] z"`:  `1.1"x" 2.3"y, 4 [4] z"`,
		`Source: 1 [1] "x" and session 2 [3] "y"`: `1.1"x" 2.3"y"`,
		`Source: 1 [1] "he said "x" twice"`:       `1.1"he said "x" twice"`,
		`Source: 1 [1] "x" (and more)`:            `1.1"x"`,
		`Source: 1 [1], 2 [3]`:                    `1.1"" 2.3""`,
		`Source: the first session`:               `0.0""`,
		`Source: 1 [1] "x", the second one [3]`:   `1.1"x" 0.0""`,
		`Could become: a note, see 2 [3]`:         ``,
	} {
		var got []string
		f := parseFindings("## Findings\n### One\n" + line + "\n")
		for _, s := range f.sources {
			got = append(got, fmt.Sprintf(`%d.%d"%s"`, s.session, s.message, s.quote))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %s, want %s", line, got, want)
		}
	}
}

func TestAnExcludedSessionDoesNotComeBack(t *testing.T) {
	for _, text := range []string{
		`Sources: 1 [1] "lamp", 2 [1] "Paint"`,
		"Source: 1 [1] \"lamp\"\nAlso 2 [1] \"Paint\"",
		"Source: 1 [1] \"lamp\"\nSource: 2, \"Paint\"",
	} {
		w := newWorld(t)
		dir := w.repository("lantern")
		w.twoSessions(dir)
		w.finish(dir, w.start(w.plan(dir)), "### One\nMark: useful\n"+text+"\n")
		w.scan()
		if n := w.planOf(dir, Options{}).Earlier; n > 1 {
			t.Fatalf("%d earlier findings", n)
		}
		w.cfg.Roots = append([]config.Root{}, w.cfg.Roots[0], w.cfg.Roots[2])
		if n := w.plan(dir).Earlier; n != 0 {
			t.Errorf("%q came back", text)
		}
	}
}

func TestFinishedFindingsAreNotPruned(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	w.write(filepath.Join(folder, "findings.md"), "Status: finished\n")
	if err := w.store.Prune(time.Now().Add(1000*time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if results, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil); err != nil || len(results) != 1 {
		t.Errorf("the findings are lost: %v, %v", results, err)
	}
}

func TestARequestMadeAgainAfterAReviewIsNew(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Do not push yet"))
	w.finish(dir, w.start(w.plan(dir)), "")
	w.claude("s2", dir, typed("Do not push yet"))
	w.claude("s3", dir, typed("Do not push yet"), answer("I will not."))
	wantParts(t, "the same request in new sessions", w.plan(dir), "s2:1-1 s3:1-2")
}

func TestALongMessageHasAFileOfItsOwn(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	long := "It starts here. " + strings.Repeat("a line of a log\n", 30_000) + "It ends here."
	w.claude("s1", dir, typed(long), answer("A long one."))
	folder := w.start(w.plan(dir))
	text := read(t, folder, "sessions", "01-1.md")
	if len(text) > 25_000 || !strings.Contains(text, "It starts here.") || !strings.Contains(text, "It ends here.") ||
		!strings.Contains(text, "characters left out; the whole text is in outputs/01/0001.txt") {
		t.Errorf("%d characters: %.200s", len(text), text)
	}
	if got := read(t, folder, "outputs", "01", "0001.txt"); got != long+"\n" {
		t.Errorf("the whole text has %d characters, want %d", len(got), len(long))
	}
}
