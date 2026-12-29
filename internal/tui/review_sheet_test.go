package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/scan"
)

// fakeReviewer records what the sheet asks for. It writes nothing.
type fakeReviewer struct {
	scanned  reviewScan
	ready    reviewReady
	everyone reviewReady // when everything is read again
	saved    []reviewSaved
	writeErr error

	asked   []string       // in order: "scan", "prepare /dir", "write claude-code 1"
	started []review.Start // each folder once, as the real one does
	during  func()         // runs while prepare counts
	stopped bool           // what prepare was asked to do was no longer wanted
}

func (f *fakeReviewer) scan(context.Context) reviewScan {
	f.asked = append(f.asked, "scan")
	return f.scanned
}

func (f *fakeReviewer) prepare(ctx context.Context, dir string, all bool) reviewReady {
	if f.during != nil {
		f.during()
	}
	f.stopped = ctx.Err() != nil
	if all {
		f.asked = append(f.asked, "prepare all "+dir)
		return f.everyone
	}
	f.asked = append(f.asked, "prepare "+dir)
	return f.ready
}

func (f *fakeReviewer) write(_ context.Context, _ *review.Plan, start review.Start) error {
	f.asked = append(f.asked, "write "+string(start.Agent))
	err := f.writeErr
	if err == nil && !slices.ContainsFunc(f.started, func(s review.Start) bool { return s.Folder == start.Folder }) {
		f.started = append(f.started, start)
	}
	if errors.Is(err, review.ErrChanged) {
		f.writeErr = nil // they changed once
	}
	return err
}

func (f *fakeReviewer) finish(_ context.Context, ended []endedAgent) []reviewSaved {
	asked := "finish"
	for _, agent := range ended {
		asked += " " + agent.dir
		if agent.review != "" {
			asked += " review " + filepath.Base(agent.review)
		}
	}
	f.asked = append(f.asked, asked)
	return f.saved
}

const reviewsDir = "/home/dev/.local/share/trailmark-reviews/open/"

func lanternPlan() *review.Plan {
	part := func(p model.Provider) review.Part { return review.Part{Session: index.SessionRow{Provider: p}} }
	return &review.Plan{
		Project: review.Project{Name: "lantern", Dir: "/work/lantern"},
		Parts:   []review.Part{part(model.ProviderClaudeCode), part(model.ProviderCodex), part(model.ProviderClaudeCode), part(model.ProviderClaudeCode)},
		Tokens:  34_812, Earlier: 5,
		Last: &review.Last{Date: time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local), Agent: model.ProviderCodex, Findings: 5, File: "/reviews/2026-12-02-a.md"},
	}
}

// reviewModel has a session of Codex selected, and a review of lantern
// to offer in three harnesses.
func reviewModel(t *testing.T) (*appModel, *fakeReviewer, *fakeOpener) {
	t.Helper()
	m, o := openerModel(t, inHarbor)
	f := &fakeReviewer{ready: reviewReady{plan: lanternPlan(), agents: []reviewAgent{
		{model.ProviderClaudeCode, reviewsDir + "1"}, {model.ProviderCodex, reviewsDir + "2"}, {model.ProviderAgy, reviewsDir + "3"},
	}}}
	f.scanned.sessions = m.sessions
	m.deps.reviews = f
	return m, f, o
}

// offered opens the sheet and waits until it offers a review.
func offered(t *testing.T, m *appModel) {
	t.Helper()
	runAll(t, m, press(m, "b"))
}

// runAll runs a command and all that follow from it.
func runAll(t *testing.T, m *appModel, cmd tea.Cmd) {
	t.Helper()
	for _, c := range parts(cmd) {
		if msg := c(); msg != nil {
			_, next := m.Update(msg)
			runAll(t, m, next)
		}
	}
}

func TestReviewSheet(t *testing.T) {
	m, f, _ := reviewModel(t)
	cwd := m.sessions[0].CWD
	cmd := press(m, "b")
	wantText(t, m, "Review past sessions", "Reading the logs…", "Esc Back", "!Copy command", "!Enter", "!Unavailable", "!Tab")
	runAll(t, m, cmd)
	if want := []string{"scan", "prepare " + cwd}; !slices.Equal(f.asked, want) {
		t.Errorf("asked for %q, want %q", f.asked, want)
	}
	wantText(t, m, "Project: lantern", "Last review: 2 Dec 2026, 5 findings", "New: 4 sessions, about 35,000 tokens (Claude Code 3 · Codex 1)",
		"Agent: Codex Tab Antigravity · Claude Code",
		"cd -- /work/lantern && codex 'Do the Trailmark review in "+reviewsDir+"2. Read SKILL.md there first.' --add-dir "+reviewsDir+"2",
		"Your agent reads the new sessions of all harnesses with their outputs, and 5 earlier findings.", "It checks what it finds against this project, and shows at most 12 findings.",
		"What it reads goes to the provider of Codex.", "The last findings are in /reviews/2026-12-02-a.md",
		`Enter Open in tmux session "harbor" (new window)`, "o Open in this terminal", "c Copy command", "Esc Back",
		"!Reading the logs", "!May be missing", "!agent_options", "!next review", "!Not finished")
	if len(f.started) != 0 {
		t.Error("a folder was written before the user asked for a review")
	}
}

func TestTheAgentOfAReview(t *testing.T) {
	for name, c := range map[string]struct {
		change func(m *appModel, f *fakeReviewer)
		want   model.Provider
	}{
		"of the last review": {func(m *appModel, f *fakeReviewer) { f.ready.plan.Last.Agent = model.ProviderAgy }, model.ProviderAgy},
		"of the session":     {func(m *appModel, f *fakeReviewer) { f.ready.plan.Last = nil }, model.ProviderCodex},
		"the last is gone":   {func(m *appModel, f *fakeReviewer) { f.ready.plan.Last.Agent = "gone" }, model.ProviderCodex},
		"the first": {func(m *appModel, f *fakeReviewer) {
			f.ready.plan.Last, f.ready.agents = nil, []reviewAgent{f.ready.agents[2], f.ready.agents[0]}
		}, model.ProviderAgy},
	} {
		m, f, _ := reviewModel(t)
		c.change(m, f)
		offered(t, m)
		wantText(t, m, "Agent: "+providerLabel(c.want))
		if m.sheet.Provider != c.want {
			t.Errorf("%s: %s", name, m.sheet.Provider)
		}
	}
}

func TestTabChangesTheAgentAndItsFolder(t *testing.T) {
	m, f, o := reviewModel(t)
	offered(t, m)
	for _, step := range []struct {
		key, agent, command string
	}{
		{"tab", "Antigravity", "agy -i 'Do the Trailmark review in " + reviewsDir + "3."},
		{"tab", "Claude Code", "claude 'Do the Trailmark review in " + reviewsDir + "1."},
		{"shift+tab", "Antigravity", "agy -i"},
		{"shift+tab", "Codex", "codex 'Do the Trailmark review in " + reviewsDir + "2."},
	} {
		runAll(t, m, press(m, step.key))
		wantText(t, m, "Agent: "+step.agent, step.command, "goes to the provider of "+step.agent, "Enter Open in tmux")
	}
	if got := o.checked[len(o.checked)-1].prepared.Args[0]; got != "codex" {
		t.Errorf("checked where %q opens", got)
	}

	// What is opened is what the sheet shows.
	press(m, "enter")
	if press(m, "tab") != nil {
		t.Error("the agent can be changed while it opens")
	}
	wantText(t, m, "Agent: Codex", "Opening…")

	f.ready.agents = f.ready.agents[:1]
	m.closeSheet()
	offered(t, m)
	press(m, "tab")
	wantText(t, m, "Agent: Claude Code", "!Tab")
}

func TestOpeningAReviewWritesItsFolderFirst(t *testing.T) {
	for key, where := range map[string]openWhere{"enter": openTmux, "o": openHere} {
		m, f, o := reviewModel(t)
		f.scanned.stats = scan.Stats{Deferred: 1_200, FailedRoots: []string{"/a", "/b"}}
		o.result = openResult{launch: "/launches/1.launch", notice: `Opened in tmux session "harbor".`}
		offered(t, m)
		cmd := press(m, key)
		wantText(t, m, "Opening…")
		deliver(t, m, cmd)
		if len(f.started) != 1 || len(o.opened) != 1 || o.where[0] != where {
			t.Fatalf("%s: written %d times, opened %d times", key, len(f.started), len(o.opened))
		}
		start, opened := f.started[0], o.opened[0].prepared
		if start.Agent != model.ProviderCodex || start.Folder != reviewsDir+"2" || start.Skill == nil || start.Now.IsZero() {
			t.Errorf("%s: started with %+v", key, start)
		}
		if want := []string{"2 folders or files could not be read", "1,200 older logs are outside your indexing period"}; !slices.Equal(start.Missing, want) {
			t.Errorf("%s: missing %q, want %q", key, start.Missing, want)
		}
		message := "Do the Trailmark review in " + reviewsDir + "2. Read SKILL.md there first."
		if want := []string{"codex", message, "--add-dir", reviewsDir + "2"}; !slices.Equal(opened.Args, want) || opened.TargetDir != "/work/lantern" || opened.SessionID != "" || opened.Env != nil {
			t.Errorf("%s: opened %+v", key, opened)
		}
		if m.overlay != overlayNone || m.review != nil || !strings.Contains(m.notice, "Opened in tmux") {
			t.Errorf("%s: the sheet is still open: %q", key, m.notice)
		}
		if watched := m.returning.launches; len(watched) != 1 || watched[0].agent.review != reviewsDir+"2" {
			t.Errorf("%s: watches %+v", key, watched)
		}
	}
}

func TestAnEarlyKeyStartsNoReview(t *testing.T) {
	m, f, o := reviewModel(t)
	m.deps.copier = &fakeClipboard{}
	cmd := press(m, "b")
	for _, key := range []string{"enter", "o", "c", "a", "tab"} {
		if press(m, key) != nil {
			t.Errorf("%q did something while the logs are read", key)
		}
	}
	runAll(t, m, cmd)
	if len(f.started) != 0 || len(o.opened) != 0 {
		t.Error("an early key was kept")
	}
	wantText(t, m, "Enter Open in tmux")
}

func TestReviewsThatAreNotOffered(t *testing.T) {
	for name, c := range map[string]struct {
		change func(m *appModel, f *fakeReviewer)
		want   string
	}{
		"a reason": {func(m *appModel, f *fakeReviewer) {
			f.ready = reviewReady{reason: "The recorded directory no longer exists: /gone"}
		}, "The recorded directory no longer exists: /gone"},
		"the scan fails": {func(m *appModel, f *fakeReviewer) {
			f.scanned = reviewScan{err: errors.New("the logs could not be read: disk full")}
		}, "No review can be started: the logs could not be read: disk full."},
		"cache is emptied": {func(m *appModel, f *fakeReviewer) { m.clearing = true }, "The cache is being cleared. Try again when that has ended."},
	} {
		t.Run(name, func(t *testing.T) {
			m, f, _ := reviewModel(t)
			c.change(m, f)
			offered(t, m)
			wantText(t, m, "Review past sessions", c.want, "Esc Back", "!Enter", "!Copy command", "!Reading the logs", "!Read everything")
			for _, key := range []string{"enter", "o", "c", "a", "tab"} {
				if press(m, key) != nil {
					t.Errorf("%q does something", key)
				}
			}
			send(m, "esc")
			if m.overlay != overlayNone || m.review != nil {
				t.Error("Esc did not close the sheet")
			}
		})
	}
}

func TestNothingNewOffersEverythingAgain(t *testing.T) {
	m, f, o := reviewModel(t)
	f.everyone = f.ready
	f.ready.plan = &review.Plan{Project: f.ready.plan.Project, Last: f.ready.plan.Last}
	offered(t, m)
	wantText(t, m, "Project: lantern", "Last review: 2 Dec 2026, 5 findings", "Nothing new since then.", "a Read everything again", "!Enter", "!Copy command", "!Agent:", "!cd --")
	if press(m, "enter") != nil || press(m, "c") != nil || press(m, "tab") != nil || len(o.checked) > 0 {
		t.Error("a review of nothing can be started")
	}
	runAll(t, m, press(m, "a"))
	if last := f.asked[len(f.asked)-1]; !strings.HasPrefix(last, "prepare all ") {
		t.Errorf("asked for %q", last)
	}
	wantText(t, m, "All: 4 sessions, about 35,000 tokens", "Your agent reads all sessions of all harnesses again", "Enter Open in tmux", "!Read everything again")

	f.everyone.plan = f.ready.plan
	m.closeSheet()
	offered(t, m)
	runAll(t, m, press(m, "a"))
	wantText(t, m, "This project has no sessions to review.", "!Nothing new", "!Read everything again")

	f.ready.plan.Last = nil
	f.everyone = f.ready
	m.closeSheet()
	offered(t, m)
	wantText(t, m, "This project has no sessions to review.", "!a Read everything", "!Last review")
}

func TestWhatAReviewLeavesOut(t *testing.T) {
	m, f, _ := reviewModel(t)
	f.scanned.stats = scan.Stats{Deferred: 1, FailedRoots: []string{"/a"}}
	p := f.ready.plan
	p.Later, p.Changed, p.Earlier, p.Gone = 3, 1, 1, 2
	p.Parts[1].Session.Partial = true
	p.Open = []review.Open{{Created: time.Date(2026, 12, 9, 8, 0, 0, 0, time.Local), Agent: model.ProviderClaudeCode}}
	f.ready.problems = []string{"Finishing a review failed: disk full."}
	m.width, m.height = 100, 50
	offered(t, m)
	wantText(t, m, "Left for the next review: 3 sessions", "Read again, because the start changed: 1 session",
		"Not included: 2 sessions of folders in this project that no longer exist",
		"May be missing: 1 folder or file could not be read, 1 log was read only in part, 1 older log is outside your indexing period",
		"Not finished: Claude Code, 9 Dec 2026. Resume its conversation from the list to go on with it.",
		"Finishing a review failed: disk full.", "and 1 earlier finding.")
	p.Open = append(p.Open, review.Open{Created: time.Date(2026, 12, 11, 8, 0, 0, 0, time.Local), Agent: model.ProviderCodex})
	p.Earlier, p.Gone = 0, 0
	wantText(t, m, "!Not included")
	wantText(t, m, "Not finished: 2 reviews, the last one Codex, 11 Dec 2026. Resume a conversation from the list to go on with it.", "with their outputs. It checks what")
}

func TestAgentOptionsAreLeftOutOfAReview(t *testing.T) {
	m, _, _ := reviewModel(t)
	m.deps.snapshotConfig = func() *config.Config {
		return &config.Config{AgentOptions: map[model.Provider][]string{model.ProviderCodex: {"--yolo"}}}
	}
	offered(t, m)
	wantText(t, m, "Your agent_options for Codex are not used here.", "!--yolo")
	runAll(t, m, press(m, "tab"))
	wantText(t, m, "Agent: Antigravity", "!agent_options")
}

func TestCopyingAReviewWritesItsFolderOnce(t *testing.T) {
	m, f, o := reviewModel(t)
	copier := &fakeClipboard{}
	m.deps.copier = copier
	offered(t, m)
	runAll(t, m, press(m, "c"))
	wantText(t, m, "Command copied to the clipboard.")
	if copier.text != m.sheet.Command || len(f.started) != 1 || len(o.opened) != 0 {
		t.Errorf("copied %q, written %d times, opened %d times", copier.text, len(f.started), len(o.opened))
	}
	runAll(t, m, press(m, "c"))
	runAll(t, m, press(m, "enter"))
	if len(f.started) != 1 || len(o.opened) != 1 {
		t.Errorf("the same command was written %d times and opened %d times", len(f.started), len(o.opened))
	}
}

func TestAFolderThatCannotBeWritten(t *testing.T) {
	m, f, o := reviewModel(t)
	copier := &fakeClipboard{}
	m.deps.copier = copier
	f.writeErr = errors.New("no space left on device")
	offered(t, m)
	runAll(t, m, press(m, "c"))
	wantText(t, m, "Nothing was copied: no space left on device", "!Copying…", "!copy it manually")
	runAll(t, m, press(m, "enter"))
	wantText(t, m, "Nothing was opened: no space left on device", "Enter Open in tmux")
	if copier.text != "" || len(o.opened) != 0 {
		t.Error("a command without its folder was used")
	}
	f.writeErr = nil
	runAll(t, m, press(m, "enter"))
	if len(o.opened) != 1 {
		t.Error("it cannot be tried again")
	}
}

func TestSessionsThatChangeAreCountedAgain(t *testing.T) {
	for _, key := range []string{"enter", "c"} {
		m, f, o := reviewModel(t)
		m.deps.copier = &fakeClipboard{}
		f.writeErr = fmt.Errorf("write: %w", review.ErrChanged)
		offered(t, m)
		runAll(t, m, press(m, "tab")) // to Antigravity
		cmd := press(m, key)
		f.ready.plan = lanternPlan()
		f.ready.plan.Tokens = 41_000
		_, again := m.Update(cmd())
		wantText(t, m, "Reading the logs…", "!The sessions changed")
		runAll(t, m, again)
		wantText(t, m, "about 41,000 tokens", "The sessions changed, so they were counted again.", "Agent: Antigravity", "Enter Open in tmux")
		if len(o.opened) != 0 {
			t.Errorf("%s: opened what was not shown", key)
		}
		runAll(t, m, press(m, "enter"))
		if len(o.opened) != 1 {
			t.Errorf("%s: it cannot be opened now", key)
		}
	}
}

func TestClosingTheSheetStopsCounting(t *testing.T) {
	m, f, _ := reviewModel(t)
	cmd := press(m, "b")
	send(m, "esc")
	m.Update(cmd())
	if m.overlay != overlayNone || m.review != nil {
		t.Error("the sheet came back")
	}
	if want := []string{"scan"}; !slices.Equal(f.asked, want) {
		t.Errorf("asked for %q after the sheet was closed", f.asked)
	}
	cmd = press(m, "b")
	f.during = func() { send(m, "esc") }
	m.Update(cmd())
	if !f.stopped || m.overlay != overlayNone {
		t.Error("the count goes on")
	}
	f.during = nil
	if m.scansRunning != 0 {
		t.Errorf("%d scans are still awaited", m.scansRunning)
	}

	// The answer to the first sheet is not for the second one.
	first := press(m, "b")
	send(m, "esc")
	press(m, "b")
	m.Update(first())
	wantText(t, m, "Reading the logs…")
}

func TestTheScanOfAReviewIsForTheListToo(t *testing.T) {
	m, f, _ := reviewModel(t)
	f.scanned.sessions = withNewSession()
	before := len(m.sessions)
	offered(t, m)
	if m.overlay != overlaySheet || len(m.sessions) != before || !m.hasPending {
		t.Error("the new session does not wait as new activity")
	}

	// The review is one of the project, not of the session.
	m, f, _ = reviewModel(t)
	f.scanned.sessions = m.sessions[1:]
	offered(t, m)
	wantText(t, m, "Project: lantern", "Enter Open in tmux")
}

func TestAReviewIsFinishedWhenItsAgentEnds(t *testing.T) {
	for name, c := range map[string]struct {
		saved []reviewSaved
		want  string
	}{
		"finished": {[]reviewSaved{{project: "lantern", findings: 3}},
			"The review of lantern is saved, with 3 findings. Press b to see where."},
		"one finding": {[]reviewSaved{{project: "lantern", findings: 1}},
			"with 1 finding. "},
		"not finished": {[]reviewSaved{{project: "lantern", open: true}},
			"The review of lantern is not finished. Resume its conversation to go on."},
		"cannot be saved": {[]reviewSaved{{project: "lantern", err: errors.New("disk full")}},
			"The review of lantern could not be saved: disk full. Press b to try again."},
	} {
		t.Run(name, func(t *testing.T) {
			m, f, o := reviewModel(t)
			f.saved = c.saved
			scans := 0
			m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) {
				scans++
				f.asked = append(f.asked, "rescan")
				return m.sessions, nil, nil
			}
			o.result = openResult{run: ran{}, launch: "/launches/1.launch"}
			o.states = map[string]launch.State{"/launches/1.launch": launch.Ended}
			offered(t, m)
			deliver(t, m, press(m, "enter"))
			_, ask := m.Update(terminalBackMsg{})
			f.asked = nil
			runAll(t, m, deliver(t, m, ask))
			if want := []string{"rescan", "finish /work/lantern review 2"}; !slices.Equal(f.asked, want) {
				t.Errorf("asked for %q, want %q", f.asked, want)
			}
			if !strings.Contains(m.notice, c.want) {
				t.Errorf("says %q, want %q", m.notice, c.want)
			}
		})
	}
}

func TestOtherAgentsCanFinishAReviewToo(t *testing.T) {
	// An open review is resumed from the list, as any conversation.
	m, f, o := reviewModel(t)
	cwd := m.sessions[0].CWD
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) { return m.sessions, nil, nil }
	o.states = map[string]launch.State{"/launches/1.launch": launch.Ended}
	openIt(t, m, o, ran{})
	for _, cmd := range comeBack(t, m, nil) {
		runAll(t, m, cmd)
	}
	if !slices.Contains(f.asked, "finish "+cwd) {
		t.Errorf("asked for %q", f.asked)
	}
}

func TestWhichAgentEnded(t *testing.T) {
	m, f, o := reviewModel(t)
	var scanErr error
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) { return m.sessions, nil, scanErr }
	dir := m.sessions[0].CWD
	f.ready.plan.Project.Dir = dir
	open := func(key, launch string) {
		o.result = openResult{launch: launch}
		runAll(t, m, press(m, key))
		deliver(t, m, press(m, "enter"))
	}
	// asked says what is finished when some agents have ended.
	asked := func(ended ...string) string {
		f.asked, o.states = nil, map[string]launch.State{"/l/review": launch.Active, "/l/other": launch.Active}
		for _, path := range ended {
			o.states[path] = launch.Ended
		}
		for _, cmd := range comeBack(t, m, nil) {
			runAll(t, m, cmd)
		}
		return strings.Join(f.asked, ", ")
	}
	open("b", "/l/review")
	open("r", "/l/other")
	if got := asked("/l/other"); got != "finish "+dir {
		t.Errorf("another agent in the folder ended: %q", got)
	}
	if got := asked(); got != "" {
		t.Errorf("no agent ended: %q", got)
	}
	open("r", "/l/other")
	if got, want := asked("/l/other", "/l/review"), "finish "+dir+" review 2 "+dir; got != want {
		t.Errorf("both ended: %q, want %q", got, want)
	}

	// Without the last messages of its agent, a review is not finished
	// yet. It is when the sheet opens.
	scanErr = errors.New("disk full")
	open("r", "/l/other")
	if got := asked("/l/other"); got != "" {
		t.Errorf("after a scan that failed: %q", got)
	}
}

func TestAnAgentThatCouldNotStartHasNoConversation(t *testing.T) {
	m, f, o := reviewModel(t)
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) { return m.sessions, nil, nil }
	f.saved = []reviewSaved{{project: "lantern", open: true}}
	o.result = openResult{run: ran{}, launch: "/launches/1.launch"}
	o.states = map[string]launch.State{"/launches/1.launch": launch.Ended}
	offered(t, m)
	deliver(t, m, press(m, "o"))
	for _, cmd := range comeBack(t, m, errors.New("exec format error")) {
		runAll(t, m, cmd)
	}
	if !strings.Contains(m.notice, "exec format error") {
		t.Errorf("the reason is lost: %q", m.notice)
	}
}

func TestTheAgentStaysWhileItsCommandIsCopied(t *testing.T) {
	m, _, _ := reviewModel(t)
	copier := &fakeClipboard{}
	m.deps.copier = copier
	offered(t, m)
	cmd := press(m, "c")
	if press(m, "tab") != nil {
		t.Error("the agent can be changed before its command is copied")
	}
	runAll(t, m, cmd)
	wantText(t, m, "Agent: Codex", "Command copied to the clipboard.")
	if copier.text != m.sheet.Command {
		t.Errorf("copied %q, but shows %q", copier.text, m.sheet.Command)
	}
	runAll(t, m, press(m, "tab"))
	wantText(t, m, "Agent: Antigravity", "!Command copied")
}

func TestCopyingTwiceWithoutAFolder(t *testing.T) {
	m, f, _ := reviewModel(t)
	m.deps.copier = &fakeClipboard{}
	f.writeErr = errors.New("no space left on device")
	offered(t, m)
	first, second := press(m, "c"), press(m, "c")
	runAll(t, m, first)
	runAll(t, m, second)
	wantText(t, m, "Nothing was copied: no space left on device", "!Copying…")
}

func TestCopyingAReviewWithoutAnOpener(t *testing.T) {
	m, f, _ := reviewModel(t)
	copier := &fakeClipboard{}
	m.deps.copier, m.deps.opener = copier, nil
	offered(t, m)
	wantText(t, m, "c Copy command", "!Enter")
	runAll(t, m, press(m, "c"))
	if len(f.started) != 1 || copier.text != m.sheet.Command {
		t.Errorf("copied %q for %d folders", copier.text, len(f.started))
	}
}

func TestReviewKeyInOtherViews(t *testing.T) {
	m, _, _ := reviewModel(t)
	send(m, "enter")
	offered(t, m)
	wantText(t, m, "Project: lantern")
	send(m, "esc")
	if m.focus != focusOverview && !m.overviewOpen {
		t.Error("Esc does not lead back to the overview")
	}

	m, _, _ = reviewModel(t)
	m.deps.reviews = nil
	if press(m, "b") != nil || m.overlay != overlayNone || !strings.Contains(m.notice, "Reviews are not available") {
		t.Errorf("without reviews: %q", m.notice)
	}

	m, _, _ = reviewModel(t)
	send(m, "?")
	wantText(t, m, "b Review the past sessions of the project")
	send(m, "esc")
	wantText(t, m, "b Review")
}

func TestReviewSheetFitsEveryTerminal(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {60, 16}, {80, 24}, {120, 40}, {200, 60}} {
		m, f, _ := reviewModel(t)
		f.ready.plan.Project.Name = strings.Repeat("lantern\x1b[31m", 20)
		f.ready.plan.Later = 2
		m.width, m.height = size[0], size[1]
		cmd := press(m, "b")
		check := func(when string) {
			view := m.View().Content
			if got := lipgloss.Height(view); got != size[1] {
				t.Errorf("%v %s: %d lines", size, when, got)
			}
			for _, line := range strings.Split(view, "\n") {
				if lipgloss.Width(line) > size[0] {
					t.Errorf("%v %s: a line of %d columns: %q", size, when, lipgloss.Width(line), line)
				}
			}
			if strings.Contains(view, "\x1b[31m\x1b[31m") || !strings.Contains(sheetText(m), "Esc") {
				t.Errorf("%v %s: Esc is not shown:\n%s", size, when, sheetText(m))
			}
		}
		check("reading")
		runAll(t, m, cmd)
		check("ready")
		wantText(t, m, "Enter Open in tmux")
		for range 60 {
			send(m, "j")
		}
		check("scrolled")
	}
}
