package launch

import (
	"context"
	"os"

	"github.com/juanrubio/trailmark/internal/tmux"
)

// comeBack brings the user back from the agent's window to Trailmark.
// tmux itself would show another window, or leave when there is none. A
// terminal that no longer shows the agent has moved on, and stays.
func comeBack(to Return) {
	if to.Tmux == "" {
		return
	}
	ctx, own := context.Background(), os.Getenv("TMUX_PANE")
	t := tmux.Tmux{Program: to.Tmux, Env: os.Environ()}
	clients, err := t.Clients(ctx)
	if err != nil {
		return // there is nobody left to tell
	}
	for _, c := range clients {
		switch {
		case c.PaneID != own:
		case to.Pane == "" && c.On(to.Terminal):
			_ = t.Detach(ctx, c.Name)
		case to.Pane != "" && c.Name == to.Client && c.PID == to.ClientPID:
			_ = t.Switch(ctx, c.Name, to.Pane)
		}
	}
}
