package review

import (
	"fmt"

	"github.com/juanrubio/trailmark/internal/model"
)

// Agents are the harnesses that Trailmark can start a review in.
func Agents() []model.Provider {
	return []model.Provider{model.ProviderClaudeCode, model.ProviderCodex, model.ProviderAgy}
}

// Command returns the arguments that start a harness with the review in
// a folder. The message comes first: Claude Code takes everything after
// --add-dir for another folder. No option here answers a question of the
// harness for its user.
func Command(agent model.Provider, folder string) ([]string, error) {
	message := Message(folder)
	switch agent {
	case model.ProviderClaudeCode:
		return []string{"claude", message, "--add-dir", folder}, nil
	case model.ProviderCodex:
		return []string{"codex", message, "--add-dir", folder}, nil
	case model.ProviderAgy:
		return []string{"agy", "-i", message, "--add-dir", folder}, nil
	}
	return nil, fmt.Errorf("Trailmark cannot start a review in %s", agent.Label())
}
