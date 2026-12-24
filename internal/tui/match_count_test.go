package tui

import (
	"context"
	"strings"
	"testing"
)

// The count above the status is of messages; one can hold several matches.
func TestTranscriptFooterCountsMatchingMessages(t *testing.T) {
	for want, seqs := range map[string][]int{
		"1 matching message":  {1},
		"2 matching messages": {1, 2},
	} {
		m := testModel(t)
		m.deps.inSession = func(context.Context, string, string) ([]int, error) { return seqs, nil }
		send(m, "t")
		send(m, "/")
		send(m, "x")
		send(m, "enter")
		found := false
		for line := range strings.SplitSeq(m.transcriptFooter(m.transcript), "\n") {
			found = found || strings.Contains(line, want) && !strings.Contains(line, want+"s")
		}
		if !found {
			t.Errorf("footer lacks %q:\n%s", want, m.transcriptFooter(m.transcript))
		}
	}
}
