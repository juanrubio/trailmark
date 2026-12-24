# Design: open sessions from Trailmark, with or without tmux

**Status: implemented on 2026-12-24**, both steps of section 12. Written
against version 0.8.0. How it behaves today is in [UX.md](../UX.md) and
[configuration.md](configuration.md#opening-conversations).

## 1. Intent

People move between projects and forget which harness they last used in
each one. Trailmark already knows. Today it prepares a command to copy;
the user then opens a terminal session, goes to the folder, and pastes.
Finding the project in Trailmark should be enough to be back at work in it.

A common habit is one tmux session per project, named after its folder.
The design follows it: opening a conversation creates or joins that
session.

This reversed a product rule. `AGENTS.md`, `PRD.md`, `UX.md`, `MRD.md`,
`README.md` and `docs/providers.md` said Trailmark never launches agents,
and called launching a later decision. This document is that decision.

## 2. Goals

- Open Resume, Fork and Clean session directly, in tmux or in the
  current terminal.
- Come back to Trailmark, in the same place, after leaving the agent.
- Never open the same conversation twice from Trailmark without saying
  so first, with or without tmux. Conversations opened outside Trailmark
  are recognized where the harness leaves evidence (section 7).
- Never reuse or disturb an unrelated tmux session with the same name.
- List the existing tmux sessions on their own screen and attach to them.

## 3. Non-goals

- Closing, renaming or rearranging tmux sessions and windows.
- Marking open conversations in the main session list. It needs
  continuous checking; it can follow later.
- Starting several conversations at once in the background.
- Other multiplexers (screen, zellij).
- New command-line options. Everything stays inside the TUI.

## 4. What would make this a failure

- It needs anything beyond `tmux` itself. **Only the `tmux` program is
  ever run**, never a wrapper such as byobu. Sessions made by a wrapper
  are ordinary tmux sessions and are listed like any other.
- It makes Trailmark worse without tmux. Opening in the current terminal
  and copying must work fully when tmux is missing.
- It runs something the user did not see. The sheet shows the command,
  and what runs is that command.
- It writes to a harness's files. Checking what is open is read-only.
  Trailmark writes only in its own data directory.

## 5. Approaches considered

1. **Trailmark steps aside and comes back (chosen).** It hands the
   terminal to the agent or to tmux, and redraws when that ends. Cost:
   a Trailmark process stays alive behind the agent.
2. **Trailmark closes and the agent replaces it.** Simplest, and leaves
   nothing behind, but Trailmark must be started again every time.
3. **Trailmark opens it in the background.** Good for starting several
   projects, but the user must switch by hand and it needs tmux.

The user picked 1 because the point is moving between projects.

## 6. Opening a conversation

`r`, `f` and `n` open the same sheet as today, with the command first
and new actions:

```
 Resume session

 Fix the flaky checkout test
 Provider: Claude Code

 Command
 cd -- /home/user/projects/harbor && claude --resume 0000…0002

 What happens
 Continues the same native conversation with its existing history.

 Target directory
 /home/user/projects/harbor

 Enter Open in tmux session "harbor" (new window)
 o Open in this terminal   c Copy command   Esc Back
```

- **Enter** opens in tmux when tmux is available, otherwise in this
  terminal. The line names the session that will be used and says
  whether it is new. Enter copies today; copying moves to `c` alone.
- **`o`** always opens in this terminal.
- If the command does not fit at the first scroll position, the sheet
  says that more of it is below.
- When no command can be prepared, the reasons shown today stay, and
  neither opening nor copying is offered.
- Opening has further conditions, each with its own reason on the sheet,
  while copying stays available:
  - The recorded directory is an absolute path without `.` or `..`
    parts. A shell and the system resolve `..` after a symlink
    differently, so the agent could start somewhere else.
  - The harness is found on `PATH` through an absolute entry.
  - For Resume and Fork, the conversation's store belongs to the
    provider home the command will use. `HomeEnv` returns nothing both
    for the default home and for an archive it cannot place, and the
    second could open another copy of the conversation.

One sheet makes one launch. A check that finishes for a sheet no longer
shown is dropped, Enter waits for a running check, repeated presses
start nothing more, and a scan that removes the session closes the sheet
with a notice.

### The supervisor

Trailmark does not run the agent through a shell. It runs a second copy
of itself as a small supervisor, in tmux or in this terminal, which:

1. records the launch (section 7), or stops and says that the
   conversation is already open;
2. starts the harness directly, as a program with a list of arguments,
   in the recorded directory;
3. waits for it, reports a failure, and brings the user back.

It gets the path of one launch file, written by Trailmark with `0600`
permissions in a folder of its data directory: provider, source store,
session ID, action, program, arguments, directory, environment changes,
and where to return. The internal argument that starts the supervisor is
not a user option: it stays out of `--help` and refuses anything but a
valid launch file.

The displayed command and the program with its arguments come from one
source. A test must show that a POSIX shell reads the displayed command
as exactly those arguments, directory and environment.

A shell wrapper was tried and rejected. Ctrl+C kills it before it can
bring the user back, and the ways around that behave differently in
`dash` and `bash`. A prototype of the supervisor passed the same trials
in tmux and directly in a terminal:

- Ctrl+C and Ctrl+Z reach the agent and never end the supervisor. The
  supervisor catches these signals rather than ignoring them, because
  an ignored signal stays ignored in the agent.
- An agent that stops (Ctrl+Z) is continued at once: there is no shell
  to resume it from.
- In this terminal, the supervisor gets its own foreground process
  group, and Trailmark takes the terminal back afterwards.

**Environment.** A tmux server has its own environment: new windows get
Trailmark's `PATH`, but not its other variables (tested). The supervisor
therefore sets or clears `HOME`, `CODEX_HOME` and `CLAUDE_CONFIG_DIR` to
match Trailmark's own, then applies the change the prepared command
shows. The rules for which provider home may be named stay as they are.
It removes empty and relative entries from `PATH`: they would point into
the project's folder, and harnesses look up other programs themselves.

### In tmux

The supervisor runs in its own window, in a session chosen like this:

| Session with that name | Result |
| --- | --- |
| None | Create it |
| Exists, same project | Add a window to it |
| Exists, different project | Use `harbor-2`, then `harbor-3`, by the same rules |

- **Name:** the folder at the top of the Git checkout holding the
  recorded directory (`pathInfo.top`), or the recorded directory outside
  Git. A linked worktree is its own checkout and keeps its own name.
- **Same project:** `resolvePath` gives the session's `session_path` the
  same checkout, or outside Git the same directory. Being inside the
  folder is not enough, because of nested repositories and submodules.
  An unreadable path never matches. A session of the same project with
  another name is not joined: its folder alone does not say what it is
  for.
- tmux replaces `.` and `:` in names with `_`, so compare names after
  the same replacement. Target sessions by ID, never by name: a bare
  name also matches as a prefix.
- **Decide again just before opening.** If the sessions have changed and
  the destination is no longer the one shown, update the sheet and wait
  for another Enter.
- **Inside tmux** means that the pane named by `$TMUX_PANE` exists on
  the server named by `$TMUX`, and that its `pane_tty` is Trailmark's
  terminal. Otherwise `$TMUX` is stale or inherited, and Trailmark
  behaves as outside.
- **Outside tmux:** create the session or window detached, then attach.
  Give a new session the current terminal's size; a new window takes its
  session's size and is resized on attaching.
- **Inside tmux:** switch the client to that window. With several
  terminals on Trailmark's pane, use the client tmux picks for that
  pane: it is the most recently active one, so the one where the key
  was pressed (tested with two).
- If the window opens but cannot be shown, say so and name the session.
  If tmux does not answer in time, say that it may have opened, and
  never retry or fall back by itself.

### Coming back

| Event | What happens |
| --- | --- |
| Agent ends normally, or with status 130 (Ctrl+C) | Back to Trailmark |
| Agent fails | The supervisor shows "The agent ended with status N. Press Enter to close." under the agent's message, then back to Trailmark |
| User detaches, outside tmux | Back to Trailmark; the agent keeps running |
| User detaches or switches away, inside tmux | tmux's own behaviour; the agent and Trailmark keep running |
| The client no longer shows the agent's pane | The user has moved on: leave the client where it is |
| Window killed, tmux server gone, or Trailmark closed | tmux's own behaviour |
| The supervisor is killed, in Trailmark's own terminal | The agent is hung up, as if its window had closed; Trailmark takes the terminal back and says that the agent was interrupted |

tmux does not bring the user back by itself: when a window closes it
shows another one, and when the last closes it leaves tmux. The
supervisor detaches Trailmark's client (outside tmux) or switches it to
Trailmark's pane (inside). It first checks that the client still shows
the agent's pane. Outside tmux, the client is the one on Trailmark's
terminal; inside, it must have the recorded name and process ID. Both
ways were tried with an attached client.

Selection, filters and scroll are as the user left them. When the agent
ends, or the user detaches, Trailmark starts a new scan: `R` is not
enough, because it may only apply results that were already waiting. The
result is applied at once if the user is still in the list or overview
with nothing open over it; otherwise it waits as New activity, as today.
It must not change the time window.

Inside tmux, Trailmark learns that the agent ended by asking once a
second whether that launch is still running (section 7), only while it
has opened agents. That also notices killed windows and a lost server.

## 7. Conversations that are already open

Opening one conversation twice puts two agents on the same history.
Before **Resume**, Trailmark checks. Fork and Clean start separate
conversations, so they need no check.

```
 This conversation is already open in tmux session "harbor", window 1.

 Enter Go to it   f Fork it instead   a Open anyway   Esc Back
```

- "Go to it" appears only when it is in tmux. Otherwise the message says
  it is open in another terminal, and Enter does nothing.
- "Fork it instead" appears only when the harness supports it.
- "Open anyway" returns to the normal sheet, with the warning kept. It
  covers that one launch.
- The check runs in the background when the sheet opens. The supervisor
  repeats the whole check just before it starts the agent, and that one
  decides. Copying is available throughout.

### Opened by Trailmark

The launch file doubles as the record that an agent is running. The
supervisor holds an operating system lock on it (`flock`) while the
agent runs. The lock counts, not the file: an unlocked file means
nothing is running.

- **One shared lock makes the check safe.** For the short time it needs
  to look at all launch files, refuse or lock its own, and start the
  agent, the supervisor also holds one lock common to all launches.
  When ten copies started at the same moment, one got through.
- **Every launch counts**, whatever its action. After "Open anyway", the
  conversation stays open until the last of its agents has ended.
- **The agent inherits the lock**, so if the supervisor is killed the
  conversation still counts as open while the agent lives. When the
  agent ends, the supervisor unlocks explicitly, before showing any
  message, so a background program the agent left behind does not keep
  the conversation open.
- A conversation is identified by provider, source store and session ID
  together.
- The file records the supervisor's process ID. In tmux that is the
  pane's `pane_pid`, which gives the window to go to and the harness to
  show in section 8.
- Unlocked files are deleted under the shared lock once they are a day
  old, so a launch that is just starting is never removed.
- It works for every harness, with and without tmux, on Linux and macOS.

Simultaneous starts, "Open anyway", a killed supervisor and a leftover
background program were tried with a prototype on Linux. It also builds
for macOS, but has not been run there.

**Limits.** Fork and Clean create conversations whose ID Trailmark does
not learn. If one is resumed later while still running, only the
evidence below can tell; without any, show the note described for Codex.
Trailmark copies with different data directories are separate on purpose
and do not see each other's launches.

### Opened outside Trailmark

What can be known, observed on one Linux machine on 2026-12-24. None of
it is a documented interface, so anything unreadable, unfamiliar or on
another platform means "unknown". When unknown, open normally and claim
nothing.

| Harness | Evidence |
| --- | --- |
| Claude Code | `<home>/sessions/<pid>.json` holds `pid`, `sessionId` and `procStart`. It counts only if that process runs and `procStart` equals its start time in `/proc/<pid>/stat` (field 22, clock ticks since boot). |
| Antigravity | `<home>/presence/<conversation id>.lock` is locked while open. The files remain afterwards, so existence proves nothing. Look for the file's device and inode in `/proc/locks`; do not take the lock, which could disturb the harness. |
| Codex | No evidence found yet. If Trailmark started a Codex conversation with an unknown ID in the same folder, or a `codex` process other than its `app-server` runs there, show "Codex is running in this folder; it may have this conversation open" as a note, without the warning step. |

- Look only in provider homes Trailmark already reads for sessions.
  Read regular files only, never through a symlink, with a size limit.
  Never open the `.key` files beside Claude Code's records.
- An agent can move to another conversation while it runs. Where the
  harness's own record names one for that process, Trailmark's launch
  counts as that conversation and no longer as the first.
- To find the tmux window of a process, follow its parent processes until
  one is a pane's `pane_pid`.

## 8. The tmux screen

`x` opens it from the session list and the overview. `T` is not free: in the
overview it opens the transcript at the initial request.

```
 tmux · 2 sessions
 ─────────────────────────────┬────────────────────────────────────
  harbor          3 windows   │ Claude Code
    0  zsh                    │ ~/projects/harbor
  ▌ 1  Claude Code            │
    2  npm                    │ Conversation
                              │ Fix the flaky checkout test
  atlas           1 window    │
    0  ssh (ended)            │ Last active  2h ago
                              │ Attached     no
 ─────────────────────────────┴────────────────────────────────────
 ↑↓ Select   Enter Attach   / Filter   R Refresh   Esc Back
```

- Lists every session on the tmux server Trailmark would use, not only
  those with agents or opened by Trailmark.
- The selection moves over windows, identified by session ID and window
  ID together: a window can be linked into several sessions. **Enter**
  attaches with that window current, or switches to it inside tmux.
  Outside tmux, detaching returns to this screen, refreshed.
- Attaching never detaches other terminals. As usual in tmux, terminals on
  the same session show the same window, so they follow the selection.
- Windows are labelled by what runs in them: the harness, from section 7
  or the command name, or else the command. With several panes, the
  active pane counts if it runs an agent, else the first that does, and
  "+1" says there are more. A dead pane is marked "ended". tmux's own
  window names are often meaningless.
- **Conversation** appears only when section 7 identifies it and it is
  in the index.
- Read on opening, on `R`, and on return. No polling. A result that
  arrives after the user has left or asked again is dropped. If the
  selected window has gone, select the nearest and say so.
- With no sessions or no server: "No tmux sessions. Open a conversation
  with r, f or n to start one." Without tmux: "tmux is not installed, or
  not on your PATH."
- Same conventions as the other views: narrow layout, both themes, `?`
  help, `/` filter, and wrapping hints.

## 9. Extra options per harness

Some people always start a harness with the same options. An optional
setting in `config.json` adds them to every prepared command, opened or
copied:

```json
"agent_options": { "claude-code": ["--model", "opus"] }
```

It is empty by default, so commands stay as they are today. Each entry
is one argument, added at the end of the command. Entries with control
characters are refused. Trailmark does not judge what an option means:
the sheet shows the full command, and the documentation says not to use
options that choose a conversation. It is edited in the file only, and
Settings shows that it is active.

## 10. Safety

Folder names and session IDs come from log files, so they are untrusted.

- The agent is started without a shell (section 6), so there is nothing
  to escape in its arguments. Everything `continuation.Prepare` refuses
  today is still refused.
- **tmux expands `#{…}` and runs `#(…)` in some arguments.** Tested with
  tmux 3.6: a folder named `a#(touch pwned)b` ran the command through
  both `-c` and `-s`.
  - Never pass a folder with `-c`. Start the `tmux` process in that
    folder instead; sessions and windows then get the exact path.
    Doubling the `#` is not enough: `x##[b` stays as it is.
  - In session names, replace `#` and `;` with `_`, like `.` and `:`.
    Windows are named after the harness (`claude`, `codex`, `agy`), never
    after anything from a log.
  - Pass the supervisor and its launch file as separate arguments. tmux
    then runs it directly and expands nothing in them (tested).
  - tmux reads an argument ending in `;` as the end of a command. Write
    that `;` as `\;`, in one place, for every argument.
- **Paths can contain line breaks**, and tmux prints them as they are.
  Ask for the length of each text field (`#{n:session_path}`) and read
  by length, not by separators.
- Clean tmux output with `sanitizeText` or `oneLine` when showing it,
  not before comparing it.
- Find `tmux` on `PATH` by the same rule as the harness. Every tmux
  command has a timeout, except attaching, which lasts as long as the
  user stays. Its error text is shown.

## 11. Constraints

- Go, Bubble Tea v2, no new dependencies, no network.
- Linux and macOS. Verified so far only on Linux with tmux 3.6; decide
  the minimum tmux version during the work and state it in the README.
- Tests never touch the user's tmux server, harnesses or their files.
  Model tests get a fake launcher and a fake source of open
  conversations, so that Enter can never start something real; today's
  tests that press Enter to copy move to `c`. Integration tests use fake
  harness programs, temporary homes, a private server
  (`tmux -L <name> -f /dev/null`) and a pseudo-terminal for keys and
  signals. They are skipped without tmux; CI installs it so that they
  run there.

A wrapper that configures tmux only when the server starts will not
apply its look if Trailmark started the server first. That belongs in
`docs/configuration.md`, not in code.

## 12. Order of work

1. **Opening:** the supervisor, the tmux layer, the sheet's new actions,
   the checks in section 7, extra options, and the changed product rules
   in the docs: Trailmark opens agents, and it keeps launch files in
   its data directory.
2. **The tmux screen.**

Each is useful and released on its own.

## 13. Left to the builder

- Package layout, type names, and where the tmux layer sits.
- The format of launch files, and what happens when Trailmark
  is updated while it is open.
- Exact wording, as long as it stays true to sections 6 to 8.
- How the narrow layout shows the details of a window.
- Matching other versions of the harness records as they appear.
