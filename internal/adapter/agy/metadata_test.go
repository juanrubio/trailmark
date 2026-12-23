package agy_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter/agy"
)

func TestSampleMetadata(t *testing.T) {
	s, err := (agy.Adapter{}).ParseFile(context.Background(), filepath.Join("testdata", "sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Metadata.Models) != 1 || s.Metadata.Models[0] != "gemini-4-neon-high" {
		t.Errorf("models = %v", s.Metadata.Models)
	}
	tok := s.Metadata.Tokens
	if tok.UncachedInput == nil || *tok.UncachedInput != 1650 {
		t.Errorf("uncached = %v, want 1650", tok.UncachedInput)
	}
	if tok.CacheRead == nil || *tok.CacheRead != 1250 {
		t.Errorf("cache_read = %v, want 1250", tok.CacheRead)
	}
	if tok.Input == nil || *tok.Input != 2900 {
		t.Errorf("input = %v, want 2900", tok.Input)
	}
	if tok.Output == nil || *tok.Output != 275 {
		t.Errorf("output = %v, want 275", tok.Output)
	}
	if tok.CacheWrite != nil || tok.Reasoning != nil {
		t.Errorf("unrecorded token subsets must remain nil: %+v", tok)
	}
	if s.Metadata.Outcome.Status != "completed" || s.Metadata.Outcome.DurationMS != nil {
		t.Errorf("outcome = %+v, want completed with nil duration", s.Metadata.Outcome)
	}
}

func TestMetadataDeduplicatesRepeatedStepSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dup.jsonl")
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nCheck logs\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"RUNNING","model":"gemini-4-neon-medium","input_tokens":500,"cache_read_tokens":100,"output_tokens":10}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-medium","input_tokens":500,"cache_read_tokens":100,"output_tokens":45,"content":"All clear."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := (agy.Adapter{}).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Metadata.Tokens.Input == nil || *s.Metadata.Tokens.Input != 600 || s.Metadata.Tokens.Output == nil || *s.Metadata.Tokens.Output != 45 {
		t.Errorf("repeated step_index should replace, not double-count: %+v", s.Metadata.Tokens)
	}
	if s.Metadata.Outcome.Status != "completed" {
		t.Errorf("outcome = %q, want completed", s.Metadata.Outcome.Status)
	}
}

func TestMetadataOutcomeTransitions(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "tool handoff without completion",
			body: `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"Run tests"}` + "\n" +
				`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"go test"}}]}`,
			want: "unfinished",
		},
		{
			name: "new user turn invalidates previous completion",
			body: `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"First"}` + "\n" +
				`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Done."}` + "\n" +
				`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"Second"}`,
			want: "unfinished",
		},
		{
			name: "trailing generic error",
			body: `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"First"}` + "\n" +
				`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"permission denied"}`,
			want: "error",
		},
		{
			name: "trailing error message",
			body: `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"First"}` + "\n" +
				`{"step_index":1,"source":"SYSTEM","type":"ERROR_MESSAGE","status":"DONE","error":"API unavailable"}`,
			want: "error",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, []byte(tc.body+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := (agy.Adapter{}).ParseFile(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			if s.Metadata.Outcome.Status != tc.want {
				t.Errorf("outcome = %q, want %q", s.Metadata.Outcome.Status, tc.want)
			}
		})
	}
}
