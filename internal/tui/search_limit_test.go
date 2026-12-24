package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestSessionsCutByTheSearchLimitAreNotListed(t *testing.T) {
	m := testModel(t)
	rows := fixtureSessions()
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		hit := []index.SearchHit{{SourcePath: rows[0].SourcePath, Seq: 1, Kind: "message", Snippet: "the deployment"}}
		return index.ContentResult{
			Groups: []index.ContentGroup{{Row: rows[0], Count: 9, Hits: hit}},
			Cut:    []string{rows[1].SourcePath}, // its purpose holds the word too
		}, nil
	}
	send(m, "s")
	for _, r := range "deployment" {
		m.Update(key(string(r)))
	}
	send(m, "enter")
	view := m.View().Content
	if strings.Contains(view, "Repair the deployment flow") {
		t.Errorf("a session cut by the limit was promoted:\n%s", view)
	}
	for _, size := range []int{120, 40} {
		m.width = size
		if view := m.View().Content; !strings.Contains(view, "Showing 1 of 2 sessions") {
			t.Errorf("width %d does not say results were left out:\n%s", size, view)
		}
	}
}
