// Package continuation prepares native continuation commands for a
// selected session. Preparing and copying are the only operations:
// nothing in this package executes a prepared command, creates a
// directory, or modifies a source log.
package continuation

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// Action identifies one continuation choice.
type Action string

const (
	Resume Action = "resume"
	Fork   Action = "fork"
	Clean  Action = "clean"
)

// Prepared is one continuation sheet's content.
type Prepared struct {
	Action    Action
	Title     string // Resume session, Fork session, Clean session
	History   string // plain-language history behavior
	Command   string // empty when Available is false
	Available bool
	Reason    string // why the command cannot be prepared
	TargetDir string // recorded cwd, exactly as stored
	Purpose   string
	Provider  model.Provider
	SessionID string
	DirExists bool
	// ConfigHome is a provider home named only by a configured root,
	// whose settings the command will load.
	ConfigHome string
}

// DirExists reports whether a directory currently exists. It is a
// variable so tests can simulate missing directories.
var DirExists = func(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Prepare builds the sheet content for one action and session. The
// target directory is always the session's recorded cwd; no other
// directory is ever substituted. env holds command prefixes, as returned
// by HomeEnv, that set up the native command's environment.
func Prepare(action Action, cap model.Capability, provider model.Provider, sessionID, cwd, purpose string, env ...string) Prepared {
	p := Prepared{
		Action:    action,
		TargetDir: cwd,
		Purpose:   purpose,
		Provider:  provider,
		SessionID: sessionID,
	}
	switch action {
	case Resume:
		p.Title = "Resume session"
		p.History = "Continues the same native conversation with its existing history."
	case Fork:
		p.Title = "Fork session"
		p.History = "Creates a separate native conversation branched from this session's history. The original session is unchanged."
	case Clean:
		p.Title = "Clean session"
		p.History = "Starts a new conversation with no inherited history in the same directory. Normal provider and project configuration still applies; no transcript or copied context is attached."
	}
	// Checked before any reason that quotes a value.
	if value := unsafeValue(sessionID, cwd, env); value != "" {
		p.Reason = "The " + value + " contains control or text-direction characters, so no command is prepared. Changing them would target something else."
		return p
	}
	if cwd == "" {
		p.Reason = "No working directory was recorded for this session, so no target directory can be shown or used."
		return p
	}
	p.DirExists = DirExists(cwd)
	if !p.DirExists {
		p.Reason = "The recorded directory no longer exists: " + cwd + ". Trailmark will not substitute another directory or create it."
		return p
	}
	var template string
	switch action {
	case Resume:
		template = cap.ResumeTemplate
	case Fork:
		if !cap.ForkSupported || cap.ForkTemplate == "" {
			p.Reason = "Fork unavailable for this provider: no validated native fork command is recorded."
			return p
		}
		template = cap.ForkTemplate
	case Clean:
		template = cap.CleanTemplate
	}
	if template == "" {
		p.Reason = "No validated native command is recorded for this action and provider."
		return p
	}
	if action != Clean && sessionID == "" {
		p.Reason = "The native session ID is unavailable in the source log, so this session cannot be targeted."
		return p
	}
	// Quoting does not help here: the agent would read it as an option.
	if action != Clean && strings.HasPrefix(sessionID, "-") {
		p.Reason = "The native session ID starts with \"-\", so the agent would read it as an option. No command is prepared."
		return p
	}
	// Single-pass replacement: a crafted ID containing "{cwd}" must
	// stay literal, never be re-substituted with the directory.
	cmd := strings.NewReplacer("{id}", ShellQuote(sessionID), "{cwd}", ShellQuote(cwd)).Replace(template)
	for _, assignment := range slices.Backward(env) {
		if assignment != "" {
			cmd = assignment + " " + cmd
		}
	}
	p.Command = "cd -- " + ShellQuote(cwd) + " && " + cmd
	p.Available = true
	return p
}

// HasUnsafeRunes reports whether s holds a control character (C0, DEL
// or C1) or a bidirectional embedding, override or isolate. Such text
// can act on a terminal it is pasted into, or read differently from
// what it does.
func HasUnsafeRunes(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
	})
}

// unsafeValue names the first command input holding unsafe runes.
func unsafeValue(sessionID, cwd string, env []string) string {
	switch {
	case HasUnsafeRunes(sessionID):
		return "session ID"
	case HasUnsafeRunes(cwd):
		return "recorded working directory"
	case slices.ContainsFunc(env, HasUnsafeRunes):
		return "provider home path"
	}
	return ""
}

// HomeEnv returns the prefix a command needs to reach the provider home
// holding a session with this store, or "" when none is needed.
// It is needed when that home is not the provider's default, or when
// Trailmark's own environment points somewhere else.
//
// The native tool loads settings, hooks and MCP servers from that
// home, so only a home the user chose is ever named: the default, the
// one in Trailmark's environment, or the parent of a configured root
// that is exactly <home>/sessions or <home>/projects. A store nested
// deeper under a broader root names no home.
//
// rootHome is the home's path when only a configured root vouches for
// it, so the caller can say whose configuration the command will use.
// A clean session needs no history, so it never takes such a home.
func HomeEnv(action Action, provider model.Provider, store string, roots []config.Root) (assignment, rootHome string) {
	var variable, dotDir, subDir string
	sessions := store
	switch provider {
	case model.ProviderCodex: // store is <home>/sessions
		variable, dotDir, subDir = "CODEX_HOME", ".codex", "sessions"
	case model.ProviderClaudeCode: // store is <home>/projects/<encoded>
		variable, dotDir, subDir = "CLAUDE_CONFIG_DIR", ".claude", "projects"
		sessions = filepath.Dir(store)
	default:
		return "", ""
	}
	userHome, err := os.UserHomeDir()
	if err != nil || store == "" {
		return "", ""
	}
	defaultHome := filepath.Join(userHome, dotDir)
	current := os.Getenv(variable)
	// Stores are resolved paths, so compare resolved forms.
	sessions = config.Canonical(sessions)
	holds := func(dir string) bool { return config.Canonical(dir) == sessions }

	home, fromRoot := "", false
	for _, known := range []string{defaultHome, current} {
		if known != "" && holds(filepath.Join(known, subDir)) {
			home = known
			break
		}
	}
	if home == "" && action != Clean {
		for _, r := range roots {
			dir := filepath.Clean(r.Path)
			if r.Provider == provider && filepath.Base(dir) == subDir && holds(dir) {
				home, fromRoot = filepath.Dir(dir), true
				break
			}
		}
	}
	if home == "" {
		return "", ""
	}
	if home, err = filepath.Abs(home); err != nil {
		return "", ""
	}
	canon := config.Canonical(home)
	if canon == config.Canonical(defaultHome) && (current == "" || config.Canonical(current) == canon) {
		return "", ""
	}
	// Claude Code keeps its state in ~/.claude.json only while the
	// variable is unset: naming ~/.claude would move it inside that
	// directory, so the variable is cleared instead. env -u is not in
	// POSIX, but GNU, BSD and macOS env all have it.
	if provider == model.ProviderClaudeCode && canon == config.Canonical(defaultHome) {
		return "env -u " + variable, ""
	}
	if fromRoot {
		rootHome = home
	}
	return variable + "=" + ShellQuote(home), rootHome
}

// RestrictSubagent withdraws Resume and Fork from a Claude Code
// subagent run, which has no session of its own to reopen. Claude Code
// records a parent ID only for subagents.
func RestrictSubagent(p Prepared, parentID string) Prepared {
	if p.Provider != model.ProviderClaudeCode || parentID == "" || p.Action == Clean {
		return p
	}
	p.Available, p.Command = false, ""
	p.Reason = "A subagent run has no session of its own to resume or fork. Open the parent session and use Resume or Fork there."
	return p
}

// ShellQuote quotes one argument for a POSIX shell command line.
// Quoting does not stop the program from reading a value that starts
// with "-" as an option; Prepare refuses such session IDs.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := !strings.HasPrefix(s, "-") // never bare, so it stands out when read
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("_@%+=:,./-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
