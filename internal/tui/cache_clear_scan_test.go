package tui

import (
	"context"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

// The rescan after a clear is counted like any other, so R can start
// a new scan once it has finished.
func TestRescanAfterClearIsCounted(t *testing.T) {
	m := testModel(t)
	m.deps.rescan = func(context.Context) ([]index.SessionRow, []string, error) {
		return fixtureSessions(), nil, nil
	}
	before := m.scansRunning
	cmd := m.finishClear(nil)
	if cmd == nil || m.scansRunning != before+1 {
		t.Fatalf("running = %d after clear, was %d", m.scansRunning, before)
	}
	m.Update(cmd())
	if m.scansRunning != before {
		t.Errorf("running = %d after the rescan, want %d", m.scansRunning, before)
	}
}
