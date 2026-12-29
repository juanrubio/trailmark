package adapter_test

import (
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter"
)

func TestSubstantiveMatchesMarkersPrecisely(t *testing.T) {
	injected := []string{
		"<system-reminder>\nnote\n</system-reminder>",
		"<command-name>/clear</command-name>",
		"<command-message>clear</command-message>",
		"<local-command-caveat>Caveat</local-command-caveat>",
		"<local-command-stdout></local-command-stdout>",
		"<local-command-stderr>oops</local-command-stderr>",
		"<environment_context> </environment_context>",
		"<INSTRUCTIONS>\nrules\n</INSTRUCTIONS>",
		"<user_instructions>rules</user_instructions>",
		"<turn_aborted>\n</turn_aborted>",
		"<recommended_plugins>\n</recommended_plugins>",
		"<task-notification>\n</task-notification>",
		"  [Request interrupted by user]\n",
		"[Request interrupted by user for tool use]",
		"This session is being continued from a previous conversation that ran out of context. Summary:",
		"# AGENTS.md instructions for /work/p",
	}
	for _, text := range injected {
		if adapter.Substantive(text) {
			t.Errorf("Substantive(%q) = true, want injected text skipped", text)
		}
	}
	real := []string{
		"<Button> ignores the disabled prop",
		"<instructions-panel> overflows on small screens",
		"<local-commander> fails to build",
		"<environment_context_loader> panics",
		"<turn_aborted_count is wrong",
		"[Request interrupted by user] keeps appearing, why?",
		"This session is being continued from a previous conversation, so reread the plan.",
		"AGENTS.md instructions are ignored by the linter",
	}
	for _, text := range real {
		if !adapter.Substantive(text) {
			t.Errorf("Substantive(%q) = false, want real user text kept", text)
		}
	}
}
