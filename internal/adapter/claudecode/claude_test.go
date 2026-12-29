package claudecode_test

import (
	"context"
	"errors"
	"github.com/juanrubio/trailmark/internal/adapter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestParseBasic(t *testing.T) {
	s, err := claudecode.Adapter{}.ParseFile(context.Background(), "testdata/session-basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("ID = %q", s.ID)
	}
	if s.CWD != "/work/example-project" {
		t.Errorf("CWD = %q", s.CWD)
	}
	if s.Purpose != "Fix the flaky checkout test" || s.PurposeOrigin != model.OriginRequestExcerpt {
		t.Errorf("Purpose = %q (%s)", s.Purpose, s.PurposeOrigin)
	}
	if s.Partial || s.ParseErrors != 0 {
		t.Errorf("Partial=%v errors=%d, want clean parse", s.Partial, s.ParseErrors)
	}
	if len(s.Messages) != 5 {
		t.Fatalf("Messages = %d, want 5 (user, text, tool_call, tool_output, text)", len(s.Messages))
	}
	if s.Messages[0].Locator.Line != 1 || s.Messages[0].Locator.RecordID != "u-1" {
		t.Errorf("first locator = %+v", s.Messages[0].Locator)
	}
	var sawTool bool
	for _, m := range s.Messages {
		if m.Kind == "tool_output" && m.Text == "ok example 0.5s" {
			sawTool = true
		}
	}
	if !sawTool {
		t.Error("tool_output message missing")
	}
	if s.StartedAt == nil || s.LastActivityAt == nil || !s.LastActivityAt.After(*s.StartedAt) {
		t.Errorf("timestamps started=%v last=%v", s.StartedAt, s.LastActivityAt)
	}
}

func TestParsePartialAndTitle(t *testing.T) {
	s, err := claudecode.Adapter{}.ParseFile(context.Background(), "testdata/session-partial.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "Native titled session" || s.PurposeOrigin != model.OriginNativeTitle {
		t.Errorf("Title=%q origin=%s", s.Title, s.PurposeOrigin)
	}
	if !s.Partial || s.ParseErrors != 1 {
		t.Errorf("Partial=%v errors=%d, want partial with 1 error", s.Partial, s.ParseErrors)
	}
	if !s.Sidechain {
		t.Error("Sidechain not detected")
	}
	if len(s.Messages) != 2 {
		t.Errorf("Messages = %d, want 2 (truncated line skipped)", len(s.Messages))
	}
}

func TestInjectedSetupSkippedAndToolInputKept(t *testing.T) {
	s, err := claudecode.Adapter{}.ParseFile(context.Background(), "testdata/session-injected.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Purpose != "Real task after setup" {
		t.Errorf("Purpose = %q, want the first substantive user request", s.Purpose)
	}
	var toolText string
	for _, m := range s.Messages {
		if m.Kind == "tool_call" {
			toolText = m.Text
		}
	}
	if toolText == "" || !strings.Contains(toolText, "internal/upload") {
		t.Errorf("tool_call text = %q, want it to include the tool input for search", toolText)
	}
}

func TestCapability(t *testing.T) {
	c := claudecode.Adapter{}.Capability()
	if !c.ForkSupported || c.ResumeTemplate == "" || c.ForkTemplate == "" || c.CleanTemplate == "" {
		t.Errorf("capability incomplete: %+v", c)
	}
}

func TestNonSessionTelemetryAndIncompleteNativeEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body          string
		notSession, partial bool
	}{
		{name: "telemetry", body: `{"event":"skill-injection","timestamp":"2026-10-15T12:00:00Z","injectedSkills":[],"matchedSkills":[],"droppedByBudget":0}`, notSession: true},
		{name: "empty file", body: ""},
		{name: "empty native message", body: `{"type":"user","sessionId":"native","message":{"role":"user","content":""}}`},
		{name: "malformed native body", body: `{"type":"assistant","message":"unfinished"}`, partial: true},
		{name: "native metadata only", body: `{"sessionId":"native","type":"future-native-record"}`},
		{name: "malformed only", body: `{"type":"user",`, partial: true},
		{name: "ambiguous mixed incomplete", body: "{\"event\":\"telemetry\"}\n{\"type\":", partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "arbitrary-name.jsonl")
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			session, err := claudecode.Adapter{}.ParseFile(context.Background(), path)
			if tc.notSession {
				if !errors.Is(err, adapter.ErrNotSession) || session != nil {
					t.Fatalf("not classified as telemetry: %v", err)
				}
				return
			}
			if err != nil || session == nil || session.Partial != tc.partial {
				t.Fatalf("native/incomplete session lost: session=%+v err=%v", session, err)
			}
		})
	}
}

func writeLog(t *testing.T, path, body string) *model.Session {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := claudecode.Adapter{}.ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSubagentIdentityComesFromThePath(t *testing.T) {
	project := filepath.Join(t.TempDir(), "proj")
	recorded := `{"type":"user","sessionId":"parent-recorded","isSidechain":true,"message":{"role":"user","content":"Synthetic subtask"}}` + "\n"
	unrecorded := `{"type":"user","isSidechain":true,"message":{"role":"user","content":"Synthetic subtask"}}` + "\n"
	cases := []struct{ path, body, id, parent string }{
		{filepath.Join(project, "parent-dir", "subagents", "agent-a.jsonl"), recorded, "agent-a", "parent-recorded"},
		{filepath.Join(project, "parent-dir", "subagents", "workflows", "run-1", "agent-b.jsonl"), unrecorded, "agent-b", "parent-dir"},
	}
	for _, tc := range cases {
		s := writeLog(t, tc.path, tc.body)
		if s.ID != tc.id || s.ParentID != tc.parent || s.Store != project || !s.Sidechain {
			t.Errorf("ID=%q ParentID=%q Store=%q Sidechain=%v, want %q %q %q true", s.ID, s.ParentID, s.Store, s.Sidechain, tc.id, tc.parent, project)
		}
	}
}

func TestSidechainOutsideSubagentsDirectoryIsUnchanged(t *testing.T) {
	project := filepath.Join(t.TempDir(), "proj")
	s := writeLog(t, filepath.Join(project, "agent-old.jsonl"),
		`{"type":"user","sessionId":"old-session","isSidechain":true,"message":{"role":"user","content":"Synthetic old sidechain"}}`+"\n")
	if s.ID != "old-session" || s.ParentID != "" || s.Store != project || !s.Sidechain {
		t.Errorf("ID=%q ParentID=%q Store=%q Sidechain=%v, want the previous behaviour", s.ID, s.ParentID, s.Store, s.Sidechain)
	}
}

// Older versions of Claude Code wrote the runs of subagents into the log
// of the session that started them.
func TestSubagentInTheLogOfItsSession(t *testing.T) {
	line := func(role, sidechain, text string) string {
		return `{"type":"` + role + `","sessionId":"main","isSidechain":` + sidechain + `,"message":{"role":"` + role + `","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	s := writeLog(t, filepath.Join(t.TempDir(), "proj", "main.jsonl"),
		line("user", "false", "Fix the parser")+line("assistant", "false", "I ask a helper.")+
			line("user", "true", "Look for the parser")+line("assistant", "true", "It is in parse.go")+
			line("assistant", "false", "Fixed."))
	if s.Sidechain || s.Purpose != "Fix the parser" {
		t.Errorf("Sidechain=%v Purpose=%q, want the session of a person", s.Sidechain, s.Purpose)
	}
	var said []string
	for _, m := range s.Messages {
		said = append(said, m.Role+": "+m.Text)
	}
	// The agent wrote the request to its helper, not the user.
	want := []string{"user: Fix the parser", "assistant: I ask a helper.", "assistant: Look for the parser", "assistant: It is in parse.go", "assistant: Fixed."}
	if !slices.Equal(said, want) {
		t.Errorf("messages %q, want %q", said, want)
	}
}

func TestNativeTitlePrecedence(t *testing.T) {
	const (
		user    = `{"type":"user","sessionId":"s","message":{"role":"user","content":"Synthetic request"}}`
		summary = `{"type":"summary","summary":"From summary"}`
		aiOld   = `{"type":"ai-title","sessionId":"s","aiTitle":"Old AI title"}`
		aiNew   = `{"type":"ai-title","sessionId":"s","aiTitle":"New AI title"}`
		aiEmpty = `{"type":"ai-title","sessionId":"s","aiTitle":""}`
		custom  = `{"type":"custom-title","sessionId":"s","customTitle":"Chosen by user"}`
		cEmpty  = `{"type":"custom-title","sessionId":"s","customTitle":""}`
	)
	cases := map[string]struct {
		lines []string
		want  string
	}{
		"ai-title":                  {[]string{user, aiOld, aiNew, aiEmpty}, "New AI title"},
		"ai-title beats summary":    {[]string{aiOld, user, summary}, "Old AI title"},
		"custom beats later others": {[]string{custom, user, aiNew, summary, cEmpty}, "Chosen by user"},
		"summary alone":             {[]string{user, summary}, "From summary"},
	}
	for name, tc := range cases {
		s := writeLog(t, filepath.Join(t.TempDir(), "s.jsonl"), strings.Join(tc.lines, "\n")+"\n")
		if s.Title != tc.want || s.PurposeOrigin != model.OriginNativeTitle {
			t.Errorf("%s: Title = %q (%s), want %q", name, s.Title, s.PurposeOrigin, tc.want)
		}
	}
}

func TestTitleOnlyLogIsASession(t *testing.T) {
	s := writeLog(t, filepath.Join(t.TempDir(), "s.jsonl"), `{"type":"ai-title","aiTitle":"Only a title"}`+"\n")
	if s.Title != "Only a title" {
		t.Errorf("Title = %q", s.Title)
	}
}
