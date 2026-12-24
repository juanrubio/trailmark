// Command trailmark launches the recent-work TUI. Phase 1 provides
// the launch interface plus discovery and indexing; the interactive
// screens arrive in later phases.
package main

import (
	"fmt"
	"os"

	"github.com/juanrubio/trailmark/internal/cli"
	"github.com/juanrubio/trailmark/internal/launch"
)

func main() {
	// Trailmark starts a second copy of itself to look after an agent.
	// It is not an option for users, so the interface does not know it.
	if len(os.Args) > 1 && os.Args[1] == launch.Argument {
		os.Exit(launch.Supervise(os.Args[2:]))
	}
	if err := cli.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "trailmark:", err)
		os.Exit(1)
	}
}
