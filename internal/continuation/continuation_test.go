package continuation_test

import (
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func init() {
	continuation.DirExists = func(path string) bool { return path != "/gone" }
}

var capCodex = model.Capability{Provider: model.ProviderCodex, ResumeTemplate: "codex resume {id}", ForkTemplate: "codex fork {id}", ForkSupported: true, CleanTemplate: "codex"}

// prepare fills a request for a session whose home is known.
func prepare(action continuation.Action, cap model.Capability, provider model.Provider, id, cwd string, env ...continuation.EnvChange) continuation.Prepared {
	r := continuation.Request{Action: action, Capability: cap, Provider: provider, SessionID: id, CWD: cwd, Purpose: "Task", Home: continuation.Home{Known: true}}
	if len(env) > 0 {
		r.Home.Env = env[0]
	}
	return continuation.Prepare(r)
}

func TestPrepareResumeQuotesArguments(t *testing.T) {
	p := prepare(continuation.Resume, capCodex, model.ProviderCodex, "id 1", "/work/my proj")
	if !p.Available {
		t.Fatalf("unavailable: %s", p.Reason)
	}
	if !strings.Contains(p.Command, "cd -- '/work/my proj'") || !strings.Contains(p.Command, "codex resume 'id 1'") {
		t.Errorf("command = %q, want quoted cwd and id", p.Command)
	}
	if p.TargetDir != "/work/my proj" {
		t.Errorf("TargetDir = %q", p.TargetDir)
	}
}

func TestPrepareMissingIDAndDir(t *testing.T) {
	p := prepare(continuation.Resume, capCodex, model.ProviderCodex, "", "/work/x")
	if p.Available || !strings.Contains(p.Reason, "session ID") {
		t.Errorf("missing ID: %+v", p)
	}
	p = prepare(continuation.Clean, capCodex, model.ProviderCodex, "", "/gone")
	if p.Available || !strings.Contains(p.Reason, "no longer exists") {
		t.Errorf("missing dir: %+v", p)
	}
	p = prepare(continuation.Clean, capCodex, model.ProviderCodex, "", "")
	if p.Available || !strings.Contains(p.Reason, "No working directory") {
		t.Errorf("missing cwd: %+v", p)
	}
}

func TestPrepareForkUnavailableAndCleanNeedsNoID(t *testing.T) {
	noFork := capCodex
	noFork.ForkSupported = false
	noFork.ForkTemplate = ""
	p := prepare(continuation.Fork, noFork, model.ProviderCodex, "id-1", "/work/x")
	if p.Available || !strings.Contains(p.Reason, "Fork unavailable") {
		t.Errorf("fork: %+v", p)
	}
	p = prepare(continuation.Clean, capCodex, model.ProviderCodex, "", "/work/x")
	if !p.Available || !strings.HasSuffix(p.Command, "&& codex") {
		t.Errorf("clean: %+v", p)
	}
	if strings.Contains(p.Command, "resume") {
		t.Error("clean command must not reference prior history")
	}
}

func TestShellQuote(t *testing.T) {
	if got := continuation.ShellQuote("/plain/path-1"); got != "/plain/path-1" {
		t.Errorf("plain = %q", got)
	}
	if got := continuation.ShellQuote("a'b"); got != `'a'\''b'` {
		t.Errorf("quoted = %q", got)
	}
}

func TestPrepareCraftedIDsStayLiteral(t *testing.T) {
	p := prepare(continuation.Resume, capCodex, model.ProviderCodex, "{cwd}", "/work/x")
	if !p.Available || !strings.Contains(p.Command, "codex resume '{cwd}'") {
		t.Errorf("crafted ID must stay a literal quoted argument: %q", p.Command)
	}
}

// A quoted value that starts with "-" still reaches the agent as an
// option.
func TestPrepareRefusesDashLeadingIDs(t *testing.T) {
	for _, action := range []continuation.Action{continuation.Resume, continuation.Fork} {
		for _, id := range []string{"-", "-c", "--some-flag"} {
			p := prepare(action, capCodex, model.ProviderCodex, id, "/work/x")
			if p.Available || p.Command != "" || !strings.Contains(p.Reason, `starts with "-"`) {
				t.Errorf("%s %q: available %v, command %q, reason %q", action, id, p.Available, p.Command, p.Reason)
			}
		}
	}
	p := prepare(continuation.Clean, capCodex, model.ProviderCodex, "--some-flag", "/work/x")
	if !p.Available || strings.Contains(p.Command, "--some-flag") {
		t.Errorf("clean session must be unaffected: %q %q", p.Command, p.Reason)
	}
}

func TestCommandLineQuotesWhatNeedsIt(t *testing.T) {
	got := continuation.CommandLine("/work/my lamps", []continuation.EnvChange{{Name: "CODEX_HOME", Value: "/data/co dex"}, {Name: "CLAUDE_CONFIG_DIR", Unset: true}},
		[]string{"claude", "Do the review. Don't stop.", "--add-dir", "/data/r"})
	want := `cd -- '/work/my lamps' && CODEX_HOME='/data/co dex' env -u CLAUDE_CONFIG_DIR claude 'Do the review. Don'\''t stop.' --add-dir /data/r`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := continuation.CommandLine("/work", nil, []string{"codex"}); got != "cd -- /work && codex" {
		t.Errorf("without changes: %s", got)
	}
}
