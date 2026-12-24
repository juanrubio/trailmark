package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux"
)

// fakeOpener records what the sheet asks for. Nothing is ever started.
type fakeOpener struct {
	found  openCheck
	result openResult

	checked []openRequest
	opened  []openRequest
	where   []openWhere
	shown   []openCheck
	went    []tmux.Window
	states  map[string]launch.State
	asked   int
	panes   []tmuxPane
	listErr error
	stores  [][]launch.Conversation
}

func (f *fakeOpener) windows(_ context.Context, stores []launch.Conversation) ([]tmuxPane, error) {
	f.stores = append(f.stores, stores)
	return f.panes, f.listErr
}

func (f *fakeOpener) check(_ context.Context, r openRequest) openCheck {
	f.checked = append(f.checked, r)
	return f.found
}

func (f *fakeOpener) open(_ context.Context, r openRequest, shown openCheck, where openWhere) openResult {
	f.opened, f.shown, f.where = append(f.opened, r), append(f.shown, shown), append(f.where, where)
	return f.result
}

func (f *fakeOpener) show(_ context.Context, at tmux.Window) openResult {
	f.went = append(f.went, at)
	return f.result
}

func (f *fakeOpener) state(path string) launch.State {
	f.asked++
	return f.states[path]
}

// ran stands for a program that takes over the terminal.
type ran struct{ name string }

func (ran) Run() error          { return nil }
func (ran) SetStdin(io.Reader)  {}
func (ran) SetStdout(io.Writer) {}
func (ran) SetStderr(io.Writer) {}

var inHarbor = openCheck{tmux: true, dest: tmux.Destination{SessionID: "$3", Name: "harbor"}}

func openerModel(t *testing.T, found openCheck) (*appModel, *fakeOpener) {
	t.Helper()
	t.Setenv("HOME", "/home/dev")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	m := testModel(t)
	for i := range m.sessions {
		m.sessions[i].Store = map[model.Provider]string{
			model.ProviderCodex: "/home/dev/.codex/sessions", model.ProviderClaudeCode: "/home/dev/.claude/projects/-work",
		}[m.sessions[i].Provider]
	}
	m.cache = listCache{}
	f := &fakeOpener{found: found}
	m.deps.opener = f
	return m, f
}

// deliver runs a command and hands over its message, as Bubble Tea does.
func deliver(t *testing.T, m *appModel, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	_, next := m.Update(cmd())
	return next
}

func sheetText(m *appModel) string { return ansi.Strip(m.View().Content) }

func wantText(t *testing.T, m *appModel, wanted ...string) {
	t.Helper()
	view := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "|", " ").Replace(sheetText(m))), " ")
	for _, want := range wanted {
		if no, ok := strings.CutPrefix(want, "!"); ok {
			if strings.Contains(view, no) {
				t.Errorf("must not show %q:\n%s", no, sheetText(m))
			}
		} else if !strings.Contains(view, want) {
			t.Errorf("does not show %q:\n%s", want, sheetText(m))
		}
	}
}

func TestSheetPutsTheCommandFirst(t *testing.T) {
	m, _ := openerModel(t, inHarbor)
	deliver(t, m, press(m, "r"))
	view, last := sheetText(m), -1
	for _, part := range []string{"Resume session", "Provider:", "Command", "codex resume", "What happens", "Continues the same native", "Target directory", "Enter Open in tmux"} {
		at := strings.Index(view, part)
		if at <= last {
			t.Errorf("%q is at %d, after something at %d:\n%s", part, at, last, view)
		}
		last = at
	}
	wantText(t, m, "!copying only", "!does not run it")
}

func TestSheetSaysWhereItOpens(t *testing.T) {
	created := openCheck{tmux: true, dest: tmux.Destination{Name: "harbor-2"}}
	for name, tc := range map[string]struct {
		check openCheck
		want  []string
	}{
		"existing session": {inHarbor, []string{`Enter Open in tmux session "harbor" (new window)`, "o Open in this terminal", "c Copy command", "Esc Back"}},
		"new session":      {created, []string{`Enter Open in tmux session "harbor-2" (new session)`, "o Open in this terminal"}},
		"no tmux":          {openCheck{}, []string{"Enter Open in this terminal", "c Copy command", "Esc Back", "!o Open", "!tmux"}},
		"old tmux":         {openCheck{tmuxReason: "tmux 3.1 is too old."}, []string{"Enter Open in this terminal", "tmux 3.1 is too old."}},
		"no harness":       {openCheck{reason: "codex was not found on your PATH."}, []string{"cannot open", "codex was not found on your PATH.", "c Copy command", "!Enter", "!o Open"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := openerModel(t, tc.check)
			cmd := press(m, "r")
			wantText(t, m, "Checking", "c Copy command", "Esc Back")
			deliver(t, m, cmd)
			wantText(t, m, append(tc.want, "!Checking")...)
			if len(f.checked) != 1 || f.checked[0].prepared.SessionID != m.sheet.SessionID || f.checked[0].width != 120 || f.checked[0].height != 40 {
				t.Errorf("checked %+v", f.checked)
			}
			if tc.check.reason != "" && (press(m, "enter") != nil || press(m, "o") != nil) {
				t.Error("a key opens what the sheet says cannot be opened")
			}
		})
	}
}

func TestOverviewSaysThatNothingStartsYet(t *testing.T) {
	m := testModel(t)
	wantText(t, m, "Opens a sheet first. Nothing starts until you confirm there.", "!no agent is launched")
}

func TestEnterOpensAndOnlyCCopies(t *testing.T) {
	for _, tc := range []struct {
		key   string
		check openCheck
		want  openWhere
	}{{"enter", inHarbor, openTmux}, {"o", inHarbor, openHere}, {"enter", openCheck{}, openHere}} {
		m, f := openerModel(t, tc.check)
		clipboard := m.deps.copier.(*fakeClipboard)
		deliver(t, m, press(m, "r"))
		f.result = openResult{run: ran{}, launch: "/launches/1.launch"}
		before := m.sel
		next := deliver(t, m, press(m, tc.key))
		if len(f.opened) != 1 || f.where[0] != tc.want || f.shown[0].dest != tc.check.dest || f.opened[0].anyway {
			t.Fatalf("%s: opened %+v where %v", tc.key, f.opened, f.where)
		}
		if next == nil || m.overlay != overlayNone || m.sel != before {
			t.Errorf("%s: the sheet must close and the program must run", tc.key)
		}
		if clipboard.text != "" {
			t.Errorf("%s copied %q", tc.key, clipboard.text)
		}
	}
	// Without a way to open, Enter does nothing.
	m := testModel(t)
	send(m, "r")
	wantText(t, m, "c Copy command", "!Enter")
	send(m, "enter")
	if m.sheetState != "" || m.overlay != overlaySheet {
		t.Errorf("Enter without opening: state %q", m.sheetState)
	}
}

func TestCopyingStaysAvailable(t *testing.T) {
	open := inHarbor
	open.found = launch.Found{Open: true}
	for name, tc := range map[string]struct {
		check openCheck
		early bool
	}{"during the check": {inHarbor, true}, "ready": {inHarbor, false}, "cannot open": {openCheck{reason: "no"}, false}, "already open": {open, false}} {
		m, f := openerModel(t, tc.check)
		cmd := press(m, "r")
		if !tc.early {
			deliver(t, m, cmd)
		}
		send(m, "c")
		if m.sheetState != "copied" || !strings.Contains(m.deps.copier.(*fakeClipboard).text, "codex resume") {
			t.Errorf("%s: state %q", name, m.sheetState)
		}
		wantText(t, m, "Command copied to the clipboard.")
		if len(f.opened) != 0 {
			t.Errorf("%s: copying opened something", name)
		}
	}
}

func TestEnterDuringTheCheckOpensOnce(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	f.result = openResult{launch: "/launches/1.launch", notice: "Opened."}
	check := press(m, "r")
	for range 3 {
		if cmd := press(m, "enter"); cmd != nil {
			t.Fatal("Enter must wait for the check")
		}
	}
	open := deliver(t, m, check)
	wantText(t, m, "Opening")
	for _, k := range []string{"enter", "o", "a", "f", "esc", "enter"} {
		if cmd := press(m, k); cmd != nil {
			t.Errorf("%s while opening gave a command", k)
		}
	}
	if m.overlay != overlaySheet {
		t.Fatal("the sheet closed while something was being opened")
	}
	deliver(t, m, open)
	if len(f.opened) != 1 || f.where[0] != openTmux {
		t.Errorf("opened %d times at %v", len(f.opened), f.where)
	}
	if m.overlay != overlayNone || m.notice != "Opened." {
		t.Errorf("overlay %v, notice %q", m.overlay, m.notice)
	}

	// The key that was pressed is the one that counts.
	m, f = openerModel(t, inHarbor)
	check = press(m, "r")
	press(m, "o")
	deliver(t, m, deliver(t, m, check))
	if len(f.where) != 1 || f.where[0] != openHere {
		t.Errorf("o during the check opened at %v", f.where)
	}
}

func TestCheckForAClosedSheetIsDropped(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	old := press(m, "r")
	press(m, "enter")
	press(m, "esc")
	if cmd := deliver(t, m, old); cmd != nil || len(f.opened) != 0 {
		t.Error("a closed sheet opened something")
	}
	press(m, "r")
	press(m, "esc")
	next := press(m, "n")
	late := openCheckedMsg{seq: m.opening.seq - 1, check: openCheck{reason: "old"}}
	m.Update(late)
	wantText(t, m, "Checking", "!old")
	deliver(t, m, next)
	wantText(t, m, "Clean session", `"harbor"`)
}

func TestDestinationThatMovedAsksAgain(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	deliver(t, m, press(m, "r"))
	moved := openCheck{tmux: true, dest: tmux.Destination{Name: "harbor-2"}}
	f.result = openResult{changed: &moved}
	if next := deliver(t, m, press(m, "enter")); next != nil {
		t.Error("nothing must run")
	}
	wantText(t, m, `Enter Open in tmux session "harbor-2" (new session)`, "press Enter again")
	f.result = openResult{notice: "Opened."}
	deliver(t, m, press(m, "enter"))
	if len(f.shown) != 2 || f.shown[1].dest != moved.dest {
		t.Errorf("opened with %+v", f.shown)
	}
}

// Only a destination that moved is about tmux's sessions.
func TestOtherChangesSayWhatChanged(t *testing.T) {
	for _, tc := range []struct {
		changed openCheck
		want    string
	}{
		{openIn(3, 1, "harbor"), "This conversation is already open"},
		{openCheck{reason: "codex was not found on your PATH."}, "codex was not found on your PATH."},
	} {
		for _, key := range []string{"enter", "o"} {
			m, f := openerModel(t, inHarbor)
			deliver(t, m, press(m, "r"))
			f.result = openResult{changed: &tc.changed}
			deliver(t, m, press(m, key))
			wantText(t, m, tc.want, "!tmux sessions have changed", "!press Enter again")
		}
	}
}

func TestSessionNamesAreSanitized(t *testing.T) {
	m, _ := openerModel(t, openCheck{tmux: true, dest: tmux.Destination{SessionID: "$3", Name: "har\x1b[31mbor"}})
	deliver(t, m, press(m, "r"))
	wantText(t, m, `Enter Open in tmux session "harbor"`)
	if strings.Contains(m.View().Content, "\x1b[31mbor") {
		t.Error("a session name is not sanitized")
	}
}

func TestOpeningErrorsStayOnTheSheet(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	deliver(t, m, press(m, "r"))
	f.result = openResult{err: errors.New("read-only \x1b[31mfile system")}
	deliver(t, m, press(m, "enter"))
	wantText(t, m, "read-only file system", "Enter Open in tmux", "c Copy command")
	if strings.Contains(m.View().Content, "\x1b[31mfile") {
		t.Error("an error message is not sanitized")
	}
	send(m, "c")
	if m.sheetState != "copied" {
		t.Error("copying must still work")
	}
}

func openIn(session, window int, name string) openCheck {
	c := inHarbor
	c.found = launch.Found{Open: true, PID: 40}
	c.at = &tmux.Pane{Window: tmux.Window{SessionID: "$" + itoa(session), WindowID: "@7", PaneID: "%9"}, SessionName: name, WindowIndex: window}
	return c
}

func TestAlreadyOpenInTmux(t *testing.T) {
	m, f := openerModel(t, openIn(3, 1, "harbor"))
	deliver(t, m, press(m, "r"))
	wantText(t, m, `This conversation is already open in tmux session "harbor", window 1.`,
		"Enter Go to it", "f Fork it instead", "a Open anyway", "c Copy command", "Esc Back", "!Open in this terminal", "!Open in tmux session")
	if cmd := press(m, "o"); cmd != nil {
		t.Error("o must do nothing before a decision")
	}
	f.result = openResult{run: ran{}}
	if next := deliver(t, m, press(m, "enter")); next == nil || len(f.went) != 1 || f.went[0].PaneID != "%9" || len(f.opened) != 0 {
		t.Errorf("went to %+v, opened %d", f.went, len(f.opened))
	}
}

func TestAlreadyOpenInAnotherTerminal(t *testing.T) {
	elsewhere := inHarbor
	elsewhere.found = launch.Found{Open: true}
	m, f := openerModel(t, elsewhere)
	deliver(t, m, press(m, "r"))
	wantText(t, m, "This conversation is already open in another terminal.", "f Fork it instead", "a Open anyway", "!Enter")
	if cmd := press(m, "enter"); cmd != nil || len(f.opened)+len(f.went) != 0 {
		t.Error("Enter must do nothing")
	}
}

func TestOpenAnywayIsForOneLaunch(t *testing.T) {
	m, f := openerModel(t, openIn(3, 1, "harbor"))
	deliver(t, m, press(m, "r"))
	press(m, "a")
	wantText(t, m, "This conversation is already open in tmux", `Enter Open in tmux session "harbor" (new window)`, "o Open in this terminal", "!Go to it")
	f.result = openResult{notice: "Opened."}
	deliver(t, m, press(m, "enter"))
	if len(f.opened) != 1 || !f.opened[0].anyway {
		t.Fatalf("opened %+v", f.opened)
	}
	deliver(t, m, press(m, "r"))
	wantText(t, m, "Enter Go to it")
	if f.checked[1].anyway {
		t.Error("the choice was kept for the next sheet")
	}
}

// The supervisor looks again only if nothing was said about "anyway".
func TestAnywayNeedsTheWarning(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	check := press(m, "r")
	press(m, "a")
	deliver(t, m, check)
	press(m, "a")
	f.result = openResult{notice: "Opened."}
	deliver(t, m, press(m, "enter"))
	if len(f.opened) != 1 || f.opened[0].anyway {
		t.Errorf("opened %+v, want an ordinary launch", f.opened)
	}
}

func TestForkInstead(t *testing.T) {
	m, f := openerModel(t, openIn(3, 1, "harbor"))
	deliver(t, m, press(m, "r"))
	f.found = inHarbor
	deliver(t, m, press(m, "f"))
	wantText(t, m, "Fork session", "codex fork", "Enter Open in tmux", "!already open")

	m, _ = openerModel(t, openIn(3, 1, "harbor"))
	noFork := testCaps()
	c := noFork[model.ProviderCodex]
	c.ForkSupported, c.ForkTemplate = false, ""
	noFork[model.ProviderCodex] = c
	m.deps.caps = noFork
	deliver(t, m, press(m, "r"))
	wantText(t, m, "Enter Go to it", "!Fork it instead")
	if press(m, "f"); m.sheet.Action != continuation.Resume {
		t.Error("f must do nothing without a fork command")
	}
}

// Enter pressed before the warning was visible must not act on it.
func TestEarlyEnterStopsAtTheWarning(t *testing.T) {
	m, f := openerModel(t, openIn(3, 1, "harbor"))
	check := press(m, "r")
	press(m, "enter")
	if next := deliver(t, m, check); next != nil || len(f.opened)+len(f.went) != 0 {
		t.Error("it acted without showing the warning")
	}
	wantText(t, m, "Enter Go to it")
}

func TestMaybeOpenIsOnlyANote(t *testing.T) {
	c := inHarbor
	c.found = launch.Found{Maybe: true}
	m, f := openerModel(t, c)
	deliver(t, m, press(m, "r"))
	wantText(t, m, "Codex is running in this folder; it may have this conversation open.", "Enter Open in tmux", "!Open anyway")
	deliver(t, m, press(m, "enter"))
	if len(f.opened) != 1 || f.opened[0].anyway {
		t.Errorf("opened %+v", f.opened)
	}
}

func TestSheetClosesWhenItsSessionIsGone(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	cmd := press(m, "r")
	press(m, "enter")
	gone, rest := m.opening.source, m.sessions[:0:0]
	for _, s := range m.sessions {
		if s.SourcePath != gone {
			rest = append(rest, s)
		}
	}
	m.Update(scanDoneMsg{sessions: rest})
	if m.overlay != overlayNone || !strings.Contains(m.notice, "no longer") {
		t.Errorf("overlay %v, notice %q", m.overlay, m.notice)
	}
	if next := deliver(t, m, cmd); next != nil || len(f.opened) != 0 {
		t.Error("a session that is gone was opened")
	}
}

// Its agent may be running by then, so the result must still arrive.
func TestOpeningEndsEvenIfTheSessionIsGone(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	deliver(t, m, press(m, "r"))
	f.result = openResult{run: ran{}, launch: "/launches/1.launch"}
	opening := press(m, "enter")
	gone, rest := m.opening.source, m.sessions[:0:0]
	for _, s := range m.sessions {
		if s.SourcePath != gone {
			rest = append(rest, s)
		}
	}
	m.Update(scanDoneMsg{sessions: rest})
	if next := deliver(t, m, opening); next == nil || len(m.returning.launches) != 1 || m.overlay != overlayNone {
		t.Errorf("the agent was not shown: overlay %v, watching %+v, notice %q", m.overlay, m.returning.launches, m.notice)
	}
}

func TestUnavailableCommandIsNotChecked(t *testing.T) {
	m, f := openerModel(t, inHarbor)
	continuation.DirExists = func(string) bool { return false }
	if cmd := press(m, "r"); cmd != nil || len(f.checked) != 0 {
		t.Error("there is nothing to check")
	}
	wantText(t, m, "Unavailable:", "Esc Back", "!Enter", "!c Copy", "!Checking")

	continuation.DirExists = func(string) bool { return true }
	press(m, "esc")
	m.sessions[0].CWD, m.sessions[0].Store = "/home/dev/../dev/x", "/fictional"
	m.cache = listCache{}
	m.sel = 0
	if cmd := press(m, "n"); cmd != nil {
		t.Error("a command Trailmark will not start needs no check")
	}
	wantText(t, m, "cannot open", `contains "." or ".."`, "c Copy command", "!Enter")
}

func TestLongCommandSaysThereIsMore(t *testing.T) {
	m, _ := openerModel(t, inHarbor)
	m.width, m.height = 80, 24
	m.sessions[0].CWD = "/" + strings.Repeat("long-directory/", 80) + "end"
	m.cache = listCache{}
	m.sel = 0
	deliver(t, m, press(m, "r"))
	wantText(t, m, "More of the command is below", "Enter Open in tmux", "Esc Back")
	for range 200 {
		press(m, "j")
	}
	wantText(t, m, "!More of the command", "Enter Open in tmux")
}

func TestSheetFitsEveryTerminal(t *testing.T) {
	long := openIn(3, 12, "a-rather-long-session-name-for-a-project")
	long.dest.Name = long.at.SessionName
	for _, size := range [][2]int{{40, 12}, {60, 16}, {80, 24}, {120, 40}} {
		for _, light := range []bool{false, true} {
			for name, tc := range map[string]struct {
				check openCheck
				keys  []string
				want  []string
			}{
				"ready":        {inHarbor, nil, []string{"Enter Open in tmux session", "Esc Back"}},
				"copied":       {inHarbor, []string{"c"}, []string{"Enter Open in tmux session", "Command copied", "Esc Back"}},
				"no tmux":      {openCheck{}, nil, []string{"Enter Open in this terminal", "Esc Back"}},
				"already open": {long, nil, []string{"already open", "Enter Go to it", "a Open anyway", "Esc Back"}},
				"open anyway":  {long, []string{"a", "c"}, []string{"Enter Open in tmux session", "Command copied", "Esc Back"}},
				"cannot open":  {openCheck{reason: "claude was not found on your PATH."}, nil, []string{"cannot open", "c Copy command", "Esc Back"}},
			} {
				m, _ := openerModel(t, tc.check)
				m.lightTheme = light
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				deliver(t, m, press(m, "r"))
				for _, k := range tc.keys {
					send(m, k)
				}
				view := m.View().Content
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Errorf("%v %s: %dx%d", size, name, lipgloss.Width(view), lipgloss.Height(view))
				}
				wantText(t, m, tc.want...)
			}
		}
	}
}
