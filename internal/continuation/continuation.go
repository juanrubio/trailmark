// Package continuation prepares native continuation commands for a
// selected session, to be shown, copied or opened. Nothing in this
// package executes a prepared command, creates a directory, or
// modifies a source log.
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
	// Review starts a new conversation that reviews a project. Its
	// command is prepared by the package review, not by Prepare.
	Review Action = "review"
)

// Prepared is one continuation sheet's content.
type Prepared struct {
	Action    Action
	Title     string // Resume session, Fork session, Clean session
	History   string // plain-language history behavior
	Command   string // empty when Available is false
	Available bool
	Reason    string // why the command cannot be prepared
	// Args, Env and TargetDir are what Command says to a shell: the
	// program and its arguments, what changes in its environment, and
	// where it runs. An agent is started from these, never by a shell.
	Args []string
	Env  []EnvChange
	// OpenReason is why Trailmark will not start this command itself.
	// It can still be copied.
	OpenReason string
	TargetDir  string // recorded cwd, exactly as stored
	Purpose    string
	Provider   model.Provider
	SessionID  string
	DirExists  bool
	// ConfigHome is a provider home named only by a configured root,
	// whose settings the command will load.
	ConfigHome string
}

// EnvChange sets one environment variable for an agent, or clears it.
type EnvChange struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	Unset bool   `json:"unset,omitempty"`
}

// Shell is the command prefix making the change, or "" for none.
func (e EnvChange) Shell() string {
	switch {
	case e.Name == "":
		return ""
	case e.Unset:
		// env -u is not in POSIX, but GNU, BSD and macOS env all have it.
		return "env -u " + e.Name
	}
	return e.Name + "=" + ShellQuote(e.Value)
}

// Home is the provider home a command will use.
type Home struct {
	Env EnvChange // zero when the command needs none
	// ConfigHome is the home's path when only a configured root vouches
	// for it, so the caller can say whose settings the command will use.
	ConfigHome string
	// Known reports that the session's store belongs to that home. A
	// store that names no home may hold a copy of the conversation.
	Known bool
}

// Request is what a command is prepared from.
type Request struct {
	Action     Action
	Capability model.Capability
	Provider   model.Provider
	SessionID  string
	CWD        string
	Purpose    string
	Home       Home
	Options    []string // the user's own arguments for this harness
}

// DirExists reports whether a directory currently exists. It is a
// variable so tests can simulate missing directories.
var DirExists = func(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Prepare builds the sheet content for one action and session. The
// target directory is always the session's recorded cwd; no other
// directory is ever substituted.
func Prepare(r Request) Prepared {
	action, cap, sessionID, cwd := r.Action, r.Capability, r.SessionID, r.CWD
	p := Prepared{
		Action:    action,
		TargetDir: cwd,
		Purpose:   r.Purpose,
		Provider:  r.Provider,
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
	if value := unsafeValue(r); value != "" {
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
	values := strings.NewReplacer("{id}", sessionID, "{cwd}", cwd)
	for _, field := range strings.Fields(template) {
		p.Args = append(p.Args, values.Replace(field))
	}
	p.Args = append(p.Args, r.Options...)
	if r.Home.Env.Name != "" {
		p.Env = []EnvChange{r.Home.Env}
	}
	p.Command = CommandLine(cwd, p.Env, p.Args)
	p.Available = true
	p.OpenReason = openReason(r)
	return p
}

// CommandLine is what to type in a shell to run a program with its
// arguments in a directory.
func CommandLine(dir string, env []EnvChange, args []string) string {
	command := "cd -- " + ShellQuote(dir) + " &&"
	for _, change := range env {
		command += " " + change.Shell()
	}
	for _, arg := range args {
		command += " " + quoteArg(arg)
	}
	return command
}

// openReason says why Trailmark cannot start the command itself. A
// shell and the system resolve ".." after a symlink differently, so
// such a directory might not be the one the shown command names.
func openReason(r Request) string {
	const unsure = ", so Trailmark cannot be sure where the agent would start."
	switch {
	case !filepath.IsAbs(r.CWD):
		return "The recorded directory is not an absolute path" + unsure
	case slices.ContainsFunc(strings.Split(r.CWD, "/"), func(part string) bool { return part == "." || part == ".." }):
		return `The recorded directory contains "." or ".."` + unsure
	case r.Action != Clean && !r.Home.Known:
		return "Trailmark cannot tell which provider home holds this conversation."
	}
	return ""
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
func unsafeValue(r Request) string {
	switch {
	case HasUnsafeRunes(r.SessionID):
		return "session ID"
	case HasUnsafeRunes(r.CWD):
		return "recorded working directory"
	case HasUnsafeRunes(r.Home.Env.Value):
		return "provider home path"
	case slices.ContainsFunc(r.Options, HasUnsafeRunes):
		return "agent_options entry in Trailmark's config.json"
	}
	return ""
}

// HomeEnv returns the provider home holding a session with this store,
// and the change a command needs to reach it. One is needed when that home is not the provider's default, or when
// Trailmark's own environment points somewhere else.
//
// The native tool loads settings, hooks and MCP servers from that
// home, so only a home the user chose is ever named: the default, the
// one in Trailmark's environment, or the parent of a configured root
// that is exactly <home>/sessions or <home>/projects. A store nested
// deeper under a broader root names no home.
//
// A clean session needs no history, so it never takes a home that only
// a configured root vouches for.
func HomeEnv(action Action, provider model.Provider, store string, roots []config.Root) Home {
	var variable, dotDir, subDir string
	sessions := store
	switch provider {
	case model.ProviderCodex: // store is <home>/sessions
		variable, dotDir, subDir = "CODEX_HOME", ".codex", "sessions"
	case model.ProviderClaudeCode: // store is <home>/projects/<encoded>
		variable, dotDir, subDir = "CLAUDE_CONFIG_DIR", ".claude", "projects"
		sessions = filepath.Dir(store)
	default:
		// No variable moves this home, so only its default can be used.
		return Home{Known: store != "" && slices.ContainsFunc(config.DefaultRootCandidates(), func(r config.Root) bool {
			return r.Provider == provider && config.Canonical(r.Path) == config.Canonical(store)
		})}
	}
	userHome, err := os.UserHomeDir()
	if err != nil || store == "" {
		return Home{}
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
		return Home{}
	}
	if home, err = filepath.Abs(home); err != nil {
		return Home{}
	}
	canon := config.Canonical(home)
	if canon == config.Canonical(defaultHome) && (current == "" || config.Canonical(current) == canon) {
		return Home{Known: true}
	}
	// Claude Code keeps its state in ~/.claude.json only while the
	// variable is unset: naming ~/.claude would move it inside that
	// directory, so the variable is cleared instead.
	if provider == model.ProviderClaudeCode && canon == config.Canonical(defaultHome) {
		return Home{Env: EnvChange{Name: variable, Unset: true}, Known: true}
	}
	found := Home{Env: EnvChange{Name: variable, Value: home}, Known: true}
	if fromRoot {
		found.ConfigHome = home
	}
	return found
}

// RestrictSubagent withdraws Resume and Fork from a Claude Code
// subagent run, which has no session of its own to reopen. Claude Code
// records a parent ID only for subagents.
func RestrictSubagent(p Prepared, parentID string) Prepared {
	if p.Provider != model.ProviderClaudeCode || parentID == "" || p.Action == Clean {
		return p
	}
	p.Available, p.Command, p.Args, p.Env, p.OpenReason = false, "", nil, nil, ""
	p.Reason = "A subagent run has no session of its own to resume or fork. Open the parent session and use Resume or Fork there."
	return p
}

// quoteArg is ShellQuote for an argument that may be an option, which
// reads better without quotes when it needs none.
func quoteArg(s string) string {
	if name, ok := strings.CutPrefix(s, "-"); ok && name != "" && ShellQuote("x"+name) == "x"+name {
		return s
	}
	return ShellQuote(s)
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
