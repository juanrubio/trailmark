package continuation_test

import (
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestHasUnsafeRunes(t *testing.T) {
	for _, r := range []rune{0, '\t', '\n', '\r', 0x1b, 0x1f, 0x7f, 0x80, 0x9b, 0x9f, 0x202a, 0x202e, 0x2066, 0x2069} {
		if !continuation.HasUnsafeRunes("a" + string(r) + "b") {
			t.Errorf("HasUnsafeRunes missed %U", r)
		}
	}
	for _, s := range []string{"", "/work/my project", `/work/it's "here"`, "/trabajo/año/日本/\u00a0\u200b\u2029\u202f\u2065\u206a"} {
		if continuation.HasUnsafeRunes(s) {
			t.Errorf("HasUnsafeRunes(%q) = true", s)
		}
	}
}

func TestPrepareRefusesControlCharacters(t *testing.T) {
	const bad = "x\x1b[201~\nrm"
	cases := []struct{ name, id, cwd, env, value string }{
		{"session ID", bad, "/work/x", "", "session ID"},
		{"directory", "id-1", "/work/" + bad, "", "working directory"},
		{"missing directory", "id-1", "/gone\u202e", "", "working directory"},
		{"provider home", "id-1", "/work/x", "/home/" + bad, "provider home"},
	}
	exists := continuation.DirExists
	t.Cleanup(func() { continuation.DirExists = exists })
	continuation.DirExists = func(path string) bool { return !strings.HasPrefix(path, "/gone") }
	for _, tc := range cases {
		for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
			p := prepare(action, capCodex, model.ProviderCodex, tc.id, tc.cwd, continuation.EnvChange{Name: "CODEX_HOME", Value: tc.env})
			if p.Available || p.Command != "" || !strings.Contains(p.Reason, tc.value) {
				t.Errorf("%s (%s): available=%v command=%q reason=%q", tc.name, action, p.Available, p.Command, p.Reason)
			}
			if continuation.HasUnsafeRunes(p.Reason) || strings.Contains(p.Reason, "201~") {
				t.Errorf("%s (%s): reason repeats the raw value: %q", tc.name, action, p.Reason)
			}
		}
	}
	for _, action := range []continuation.Action{continuation.Resume, continuation.Fork, continuation.Clean} {
		p := prepare(action, capCodex, model.ProviderCodex, "sesión 'uno'", `/trabajo/año "nuevo"/it's`, continuation.EnvChange{Name: "CODEX_HOME", Value: "/casa/año"})
		if !p.Available {
			t.Errorf("%s: ordinary non-ASCII values refused: %s", action, p.Reason)
		}
	}
}
