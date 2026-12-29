package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// A review must not leave something out and say that nothing is missing.

func TestSessionsOfFoldersThatAreGoneAreCounted(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	tree := w.worktree(dir, filepath.Join("app", ".claude", "worktrees", "feature"))
	old := filepath.Join(dir, "old", "api")
	other := w.repository(filepath.Join("app", "vendor", "lib"))
	inOther := filepath.Join(other, "sub")
	far := filepath.Join(w.base, "elsewhere")
	w.mkdir(old, inOther, far)
	for id, cwd := range map[string]string{"main": dir, "tree": tree, "old": old, "other": inOther, "far": far} {
		w.claude(id, cwd, typed("Go "+id), answer("Yes."))
	}
	w.claudeAt(filepath.Join(w.claudeRoot(), "work", "tree", "subagents", "agent-a.jsonl"), "tree", tree, typed("Look"), answer("Seen."))
	if plan := w.plan(dir); plan.Gone != 0 {
		t.Errorf("%d sessions of folders that are there", plan.Gone)
	}
	for _, gone := range []string{tree, filepath.Dir(old), inOther, far} {
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}
	}
	plan := w.plan(dir)
	wantParts(t, "after they were deleted", plan, "main:1-2")
	if plan.Gone != 2 {
		t.Errorf("%d sessions of deleted folders, want 2", plan.Gone)
	}
	if text := read(t, w.start(plan), "plan.md"); !strings.Contains(text, "- 2 sessions of folders in this project that no longer exist\n") {
		t.Errorf("plan.md does not say so:\n%s", text)
	}
	// Outside Git, a folder inside can always be another project.
	plain := filepath.Join(w.base, "plain")
	w.mkdir(plain)
	w.claude("plain", plain, typed("Go"), answer("Yes."))
	w.claude("inside", filepath.Join(plain, "gone"), typed("Go on"), answer("Yes."))
	if plan := w.plan(plain); plan.Gone != 0 {
		t.Errorf("outside Git: %d sessions of deleted folders", plan.Gone)
	}
}

func TestNothingTypedIsLost(t *testing.T) {
	for _, text := range []string{
		"AGENTS.md instructions are wrong: never run make deploy",
		"<system-reminder>Be brief</system-reminder>\n\nNever run make deploy",
		"<system-reminder>a</system-reminder> Never run make deploy <system-reminder>b</system-reminder>\nand be quick",
		// Codex writes this too, so only the file shows it.
		"<instructions>Never run make deploy</instructions>",
	} {
		w := newWorld(t)
		dir := w.repository("app")
		w.claude("s1", dir, typed(text), answer("Understood."))
		folder := w.start(w.plan(dir))
		shown := read(t, folder, "sessions", "01-1.md")
		if strings.Contains(shown, "make deploy") && !strings.Contains(text, "reminder>") {
			continue
		}
		if !regexp.MustCompile(`\n\[1\] Inserted: (instructions|notice), \d+ characters, outputs/01/0001.txt\n`).MatchString(shown) {
			t.Errorf("%q is not named:\n%s", text, shown)
		} else if got := read(t, folder, "outputs", "01", "0001.txt"); got != text+"\n" {
			t.Errorf("its file has %q", got)
		}
		if _, typed, ok := strings.Cut(text, "\n"); ok && !regexp.MustCompile(`outputs/01/0001.txt\n\n\[1\] User, [^\n]*\n`+strings.TrimSpace(typed)+`\n`).MatchString(shown) {
			t.Errorf("%q: what was typed after it is not shown:\n%s", text, shown)
		}
	}
}

func TestASessionWithTheRunOfASubagent(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	line := func(role, text, sidechain string) string {
		return `{"type":"` + role + `","sessionId":"main","cwd":"` + dir + `","isSidechain":` + sidechain + `,"message":{"role":"` + role + `","content":"` + text + `"}}` + "\n"
	}
	w.write(filepath.Join(w.claudeRoot(), "work", "main.jsonl"), line("user", "Fix the parser", "false")+
		line("user", "Look for the parser", "true")+line("assistant", "It is in parse.go", "true")+line("assistant", "Fixed.", "false"))
	plan := w.plan(dir)
	wantParts(t, "an older log", plan, "main:1-4")
	if plan.Subagents != 0 {
		t.Errorf("%d runs of subagents", plan.Subagents)
	}
	if text := read(t, w.start(plan), "sessions", "01-1.md"); strings.Count(text, "] User") != 1 {
		t.Errorf("the request to a subagent counts as typed:\n%s", text)
	}
}

func TestSessionsWithTheSameMessagesAreNamed(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	for _, id := range []string{"s1", "s2", "s3"} {
		w.claude(id, dir, typed("Commit, but do not push"), answer("Committed, not pushed."))
	}
	w.claude("s4", dir, typed("Add a lamp"), answer("Added."))
	plan := w.plan(dir)
	text := read(t, w.start(plan), "plan.md")
	if len(plan.Parts) != 2 || !strings.Contains(text, "Commit, but do not push\n   - 2 more sessions have the same messages\n   - sessions/01-1.md") || strings.Count(text, "same messages") != 1 {
		t.Errorf("%s\n%s", parts(plan), text)
	}
}

func TestReadingEverythingAgainGoesOn(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	long := strings.Repeat("a long answer goes on and on. ", 700)
	for _, id := range []string{"s1", "s2", "s3"} {
		w.claude(id, dir, typed("Go "+id), answer(long), answer(long), answer(long))
	}
	first := w.start(w.plan(dir))
	w.claude("review", dir, typed(Message(first)), answer("Five findings."))
	w.scan()
	w.finish(dir, first, "")
	wantParts(t, "after the first review", w.plan(dir), "")

	budget := Options{Budget: 30_000}
	again := w.planOf(dir, Options{All: true, Budget: budget.Budget})
	wantParts(t, "everything again", again, "s2:1-3 s3:1-4")
	abandoned := w.start(w.planOf(dir, Options{All: true}))
	if err := os.RemoveAll(abandoned); err != nil {
		t.Fatal(err)
	}
	wantParts(t, "a review that was not finished", w.planOf(dir, budget), "")

	w.now = w.now.Add(time.Hour)
	w.finish(dir, w.start(w.planOf(dir, Options{All: true, Budget: budget.Budget})), "")
	next := w.planOf(dir, budget)
	wantParts(t, "the next review", next, "s1:1-4 s2:4-4")
	if next.Changed != 0 {
		t.Errorf("%d sessions count as changed", next.Changed)
	}
	w.now = w.now.Add(time.Hour)
	w.finish(dir, w.start(next), "")
	wantParts(t, "at the end", w.planOf(dir, budget), "")
}

// Somebody can work on in the conversation of a review. That is read, but
// never the review in it.
func TestTheConversationOfAReviewStaysRead(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	folder := w.start(w.plan(dir))
	talk := []say{typed(Message(folder)), answer("Five findings.")}
	w.claude("review", dir, talk...)
	w.scan()
	w.finish(dir, folder, "")
	w.claude("review", dir, append(talk, typed("Now fix the lamp"), answer("Fixed."))...)
	w.finish(dir, w.start(w.plan(dir)), "")
	wantParts(t, "after both", w.plan(dir), "")
	wantParts(t, "everything again", w.planOf(dir, Options{All: true}), "s1:1-2 review:3-4")
}

// Two reviews read the same, and the older one ends last.
func TestALateReviewDoesNotReplaceANewerMark(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	late := w.start(w.plan(dir))
	w.now = w.now.Add(time.Hour)
	w.finish(dir, w.start(w.planOf(dir, Options{All: true})), "")
	w.finish(dir, late, "")
	wantParts(t, "after both", w.plan(dir), "")
}

// Reading twice costs tokens. Skipping goes unnoticed.
func TestAnOldReviewThatEndsLateDoesNotEndReadingAgain(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("app")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	late := w.start(w.plan(dir))
	w.now = w.now.Add(time.Hour)
	w.claude("s2", dir, typed("Add a door"), answer("Added."))
	w.scan()
	again := w.start(w.planOf(dir, Options{All: true}))
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."), typed("Paint it"), answer("Painted."))
	w.now = w.now.Add(time.Hour)
	w.finish(dir, again, "", "sessions/02-1.md")
	w.finish(dir, late, "")
	wantParts(t, "the session that only the old review read", w.plan(dir), "s1:1-4")
}

func TestFindingsThatCannotBeReadAreKept(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"too large":  func(path string) error { return os.Truncate(path, findingsLimit+1) },
		"unreadable": func(path string) error { return os.Chmod(path, 0) },
		"a folder":   func(path string) error { return errors.Join(os.Remove(path), os.Mkdir(path, 0o700)) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := w.repository("app")
			w.twoSessions(dir)
			folder := w.start(w.plan(dir))
			path := filepath.Join(folder, "findings.md")
			w.write(path, "Status: finished\n\n## Findings\n\n"+twoFindings)
			if err := spoil(path); err != nil {
				t.Fatal(err)
			}
			if _, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("the error does not say which file: %v", err)
			}
			if err := w.store.Prune(time.Now().Add(15*24*time.Hour), nil); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Error("finished findings were deleted")
			}
		})
	}
}

func TestWaysToWriteTheStatus(t *testing.T) {
	for text, want := range map[string]bool{
		"`Status: finished`": true, "Status: `finished`": true, "\ufeffStatus: finished": true, `Status: "finished"`: true,
		"**Status:** finished": true, "Status: open": false, "`Status: open`": false, "Status: not finished": false, "Status: `open`, not finished": false,
	} {
		if got := parseFindings(text).finished; got != want {
			t.Errorf("%q: finished %v", text, got)
		}
	}
}

func TestWaysToWriteASource(t *testing.T) {
	for _, source := range []string{
		`Source: 1 [1] «no push yet»`, `Source: 1 [1] 'no push yet'`, "Source: 1 [1] `no push yet`", `Source: 1 [1] - "no push yet"`,
		`Source: 1 [1] – “no push yet”`, "Sources:\n- 1 [1] \"no push yet\"\n- 2 [1] \"no push yet\"", "Sources:\n\n  * session 1, [1]: \"no push yet\"", "Sources:\n1 [1] \"no push yet\"",
	} {
		w := newWorld(t)
		dir := w.repository("lantern")
		w.twoSessions(dir)
		got := w.finish(dir, w.start(w.plan(dir)), "### One\nMark: useful\n"+source+"\nChecked: the files\n")
		plan := w.plan(dir)
		if got.NotFound != 0 || plan.Earlier != 1 {
			t.Errorf("%q: %d quotes not found, %d earlier findings", source, got.NotFound, plan.Earlier)
			continue
		}
		if text := plan.findings[0].Text; len(text) != 1 {
			t.Errorf("%q: its text is %q", source, text)
		}
	}
	// Every item below the word is a place, also one that cannot be read.
	for _, list := range []string{"Sources:\n- 1 [1] \"x\"\n- the third session", "Sources:\n- the third session\n- 1 [1] \"x\"", "Source: 1 [1] \"x\"\n- the third session"} {
		f := parseFindings("Status: finished\n## Findings\n### One\n" + list + "\n")
		if len(f.sources) != 2 || f.sources[0].session+f.sources[1].session != 1 {
			t.Errorf("%q: sources %+v", list, f.sources)
		}
	}
	// But not the other lines of a finding that is a list itself.
	f := parseFindings("Status: finished\n## Findings\n### One\n- Source: 1 [1] \"x\"\n- Kind: loose end\n- Mark: useful\n- **Checked:** the files\n- Could become: an issue\n")
	if len(f.sources) != 1 || len(f.list[0].Text) != 3 || f.list[0].Mark != "useful" {
		t.Errorf("sources %+v, finding %+v", f.sources, f.list[0])
	}
	f = parseFindings("Status: finished\n## Findings\n### One\nSource: 1 [1] \"x\"\nChecked: these say no\n- 2 [1] \"y\"\n")
	if len(f.sources) != 1 || len(f.list[0].Text) != 2 {
		t.Errorf("a list after other text: sources %+v, text %q", f.sources, f.list[0].Text)
	}
	// A place that cannot be read stays one, whatever follows it.
	f = parseFindings("Status: finished\n## Findings\n### One\nSource: the third session\n- 1 [1] \"x\"\n")
	if len(f.sources) != 2 || f.sources[0].session != 0 || f.sources[1].session != 1 {
		t.Errorf("sources %+v", f.sources)
	}
}

func TestHeadingsAroundFindings(t *testing.T) {
	for text, want := range map[string]string{
		"# Findings\n## Candidates\n### a lamp\n## Findings\n### One": "One",
		"## Findings\n### 1. One\n#### Details\ntext\n### 2. Two\n## What became of earlier findings\n- fixed\n### The lamp\n## Could not check\n- issues\n## Dropped\n- a": "One|Two",
		"## Findings\n## 1. One\n## 2. Two\n## Could not check\n### Issues":                                                                                                 "One|Two",
		"# Findings\n## One\n### More\n## Two\n# Notes\n## Three":                                                                                                           "One|Two",
		"## Findings\n#### One\n### Two\n### Three":                                                                                                                         "One|Two|Three",
	} {
		var titles []string
		for _, f := range parseFindings("Status: finished\n" + text).list {
			titles = append(titles, f.Title)
		}
		if got := strings.Join(titles, "|"); got != want {
			t.Errorf("%q: findings %q, want %q", text, got, want)
		}
	}
	f := parseFindings("Status: finished\n## Findings\n### One\n#### Details\ntext\n")
	if got := strings.Join(f.list[0].Text, "|"); got != "Details|text" {
		t.Errorf("text %q", got)
	}
}

func TestAProjectThatWasExcludedInBetween(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	w.finish(dir, w.start(w.plan(dir)), twoFindings)
	w.claude("s3", dir, typed("More"), answer("Yes."))
	plan := w.plan(dir)
	w.cfg.Roots = append([]config.Root{}, w.cfg.Roots[0], w.cfg.Roots[2]) // without s2
	w.scan()
	if _, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderCodex, Skill: skill, Now: w.now}); !errors.Is(err, ErrChanged) {
		t.Errorf("a finding of an excluded session was written: %v", err)
	}
	w.start(w.plan(dir)) // counted again, it can
}

func TestAFolderThatCannotBeDeleted(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.twoSessions(dir)
	folder := w.start(w.plan(dir))
	locked := filepath.Join(folder, "scratch")
	w.write(filepath.Join(locked, "note"), "x")
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o700)
	w.write(filepath.Join(folder, "findings.md"), "Status: finished\n## Read\n- sessions/01-1.md\n- sessions/02-1.md\n## Findings\n"+twoFindings)
	results, err := w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil)
	if err == nil || len(results) != 1 || results[0].Findings != 2 {
		t.Errorf("the first time: %+v, %v", results, err)
	}
	if results, err = w.store.FinishAll(context.Background(), w.ix, w.project(dir), w.now, nil); err == nil || len(results) != 0 || !strings.HasPrefix(err.Error(), "its folder could not be deleted: ") {
		t.Errorf("the second time: %+v, %v", results, err)
	}
}

func TestLongOutputsAreCutFirst(t *testing.T) {
	line := "\ttoken := next(tokens); password = config.Password // the token: see below\n"
	key := "-----BEGIN RSA PRIV" + "ATE KEY-----\n" + strings.Repeat(strings.Repeat("Ab3/", 16)+"\n", 200) + "-----END RSA PRIV" + "ATE KEY-----\n"
	secret := made("password = §a\n")
	text := secret + strings.Repeat(line, 60_000) + key + strings.Repeat("the end\n", 1000) + secret
	start := time.Now()
	got := output(message("tool", "tool_output", text))
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("%d characters took %s", len(text), took)
	}
	for _, not := range []string{made("§a"), "Ab3/Ab3/"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is not hidden", not)
		}
	}
	if !strings.HasPrefix(got, "password = [hidden]\n") || !strings.HasSuffix(got, "password = [hidden]\n") || strings.Count(got, "characters left out") != 1 {
		t.Errorf("%q … %q", got[:80], got[len(got)-80:])
	}
	if n := len([]rune(got)); n < outputLimit || n > outputLimit+100 {
		t.Errorf("%d characters", n)
	}
	// Most of this is hidden, so the place where it is cut comes close to
	// what is kept. No part of the key there may stay.
	const end = outputLimit/2*4 + cutMargin
	filler := "password=" + strings.Repeat("a1", 100) + " "
	for extra := 0; extra < 50; extra += 7 {
		before := strings.Repeat(filler, end/len(filler)+1)[:end-45+extra]
		text := before + " ghp_" + strings.Repeat("Lm4n", 9) + " " + strings.Repeat(filler, 1000)
		if got := output(message("tool", "tool_output", text)); strings.Contains(got, "Lm4n") {
			t.Fatalf("a part of a key with %d more", extra)
		}
		text = strings.Repeat(filler, 1000) + "ghp_" + strings.Repeat("Lm4n", 9) + " " + before
		if got := output(message("tool", "tool_output", text)); strings.Contains(got, "Lm4n") {
			t.Fatalf("a part of a key at the start of the end, with %d more", extra)
		}
	}
}

func message(role, kind, text string) index.TranscriptMessage {
	return index.TranscriptMessage{Role: role, Kind: kind, Text: text}
}
