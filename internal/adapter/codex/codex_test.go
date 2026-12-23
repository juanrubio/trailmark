package codex_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestParseBasic(t *testing.T) {
	s, err := codex.Adapter{}.ParseFile(context.Background(), "testdata/rollout-basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "019d0000-0000-7000-8000-000000000001" {
		t.Errorf("ID = %q", s.ID)
	}
	if s.CWD != "/work/codex-project" {
		t.Errorf("CWD = %q", s.CWD)
	}
	if s.Purpose != "Add a retry to the upload worker" || s.PurposeOrigin != model.OriginRequestExcerpt {
		t.Errorf("Purpose = %q (%s)", s.Purpose, s.PurposeOrigin)
	}
	if len(s.Messages) != 4 {
		t.Fatalf("Messages = %d, want 4", len(s.Messages))
	}
	if s.Messages[1].Kind != "tool_call" || s.Messages[2].Kind != "tool_output" {
		t.Errorf("tool kinds = %q, %q", s.Messages[1].Kind, s.Messages[2].Kind)
	}
	if s.Messages[0].Locator.Line != 2 {
		t.Errorf("first message line = %d, want 2", s.Messages[0].Locator.Line)
	}
}

func TestParseForkedPartial(t *testing.T) {
	s, err := codex.Adapter{}.ParseFile(context.Background(), "testdata/rollout-forked.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.ForkedFromID != "019d0000-0000-7000-8000-000000000099" {
		t.Errorf("ForkedFromID = %q", s.ForkedFromID)
	}
	if s.ParentID != "019d0000-0000-7000-8000-000000000098" {
		t.Errorf("ParentID = %q", s.ParentID)
	}
	if !s.Partial || s.ParseErrors != 1 {
		t.Errorf("Partial=%v errors=%d, want partial with 1 error", s.Partial, s.ParseErrors)
	}
}

func TestThreadNameTitle(t *testing.T) {
	a := codex.Adapter{ThreadNames: map[string]string{"019d0000-0000-7000-8000-000000000001": "Upload worker retry"}}
	s, err := a.ParseFile(context.Background(), "testdata/rollout-basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Purpose != "Upload worker retry" || s.PurposeOrigin != model.OriginNativeTitle {
		t.Errorf("Purpose = %q (%s), want native title", s.Purpose, s.PurposeOrigin)
	}
}

func TestInjectedContextSkippedAndToolArgumentsKept(t *testing.T) {
	s, err := codex.Adapter{}.ParseFile(context.Background(), "testdata/rollout-injected.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Purpose != "Ship the actual codex task" {
		t.Errorf("Purpose = %q, want the first substantive user request", s.Purpose)
	}
	var toolText string
	for _, m := range s.Messages {
		if m.Kind == "tool_call" {
			toolText = m.Text
		}
	}
	if toolText == "" || !strings.Contains(toolText, "internal/worker") {
		t.Errorf("tool_call text = %q, want it to include the tool arguments for search", toolText)
	}
}

func TestCapability(t *testing.T) {
	c := codex.Adapter{}.Capability()
	if !c.ForkSupported || c.ResumeTemplate != "codex resume {id}" || c.ForkTemplate != "codex fork {id}" {
		t.Errorf("capability = %+v", c)
	}
}

func TestToolOutputStringAndArrayShapes(t *testing.T) {
	s, err := codex.Adapter{}.ParseFile(context.Background(), "testdata/rollout-array-output.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Partial || s.ParseErrors != 0 {
		t.Errorf("Partial=%v errors=%d, want a complete session", s.Partial, s.ParseErrors)
	}
	want := []string{
		"STRING OUTPUT",
		"ARRAY OUTPUT\nSECOND PART",
		"CUSTOM ARRAY OUTPUT",
		"[non-text output]",
		"[unrecognized output]",
	}
	if len(s.Messages) != len(want) {
		t.Fatalf("Messages = %d, want %d", len(s.Messages), len(want))
	}
	for i, m := range s.Messages {
		if m.Kind != "tool_output" || m.Text != want[i] {
			t.Errorf("message %d = %s %q, want tool_output %q", i, m.Kind, m.Text, want[i])
		}
	}
}

func TestFirstSessionMetaDefinesIdentity(t *testing.T) {
	s, err := codex.Adapter{}.ParseFile(context.Background(), "testdata/rollout-two-meta.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	const child, parent = "019d0000-0000-7000-8000-00000000000c", "019d0000-0000-7000-8000-00000000000a"
	if s.ID != child || s.CWD != "/work/child" || s.ParentID != parent || s.ForkedFromID != parent {
		t.Errorf("ID=%q CWD=%q ParentID=%q ForkedFromID=%q, want the first session_meta", s.ID, s.CWD, s.ParentID, s.ForkedFromID)
	}
	if s.StartedAt == nil || s.StartedAt.Day() != 20 {
		t.Errorf("StartedAt = %v, want the first session_meta timestamp", s.StartedAt)
	}
	if s.Metadata.Git.Branch != "child-branch" {
		t.Errorf("Git.Branch = %q, want child-branch", s.Metadata.Git.Branch)
	}
}

func TestStoreIsSessionsRootForDatedLayout(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "sessions")
	cases := map[string]struct{ dir, want string }{
		"dated":      {filepath.Join(root, "2026", "12", "20"), root},
		"flat":       {filepath.Join(base, "custom"), filepath.Join(base, "custom")},
		"not digits": {filepath.Join(base, "work", "ab", "cd"), filepath.Join(base, "work", "ab", "cd")},
		"short year": {filepath.Join(base, "26", "12", "20"), filepath.Join(base, "26", "12", "20")},
	}
	body, err := os.ReadFile("testdata/rollout-basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range cases {
		if err := os.MkdirAll(tc.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(tc.dir, "rollout.jsonl")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := codex.Adapter{}.ParseFile(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if s.Store != tc.want {
			t.Errorf("%s: Store = %q, want %q", name, s.Store, tc.want)
		}
	}
}
