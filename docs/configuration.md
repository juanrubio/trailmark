# Configuration and data locations

## Configuration

Trailmark reads an optional JSON config at
`$XDG_CONFIG_HOME/trailmark/config.json` (usually
`~/.config/trailmark/config.json`). The `TRAILMARK_CONFIG_DIR`
environment variable overrides the config directory.

```json
{
  "roots": [
    {"provider": "codex", "path": "/extra/codex/sessions"}
  ],
  "memory_roots": [
    {"provider": "claude-code", "path": "/extra/claude/memory"}
  ],
  "exclusions": ["/work/private-project"],
  "disable_default_roots": false,
  "theme": "green",
  "indexing_days": 30,
  "agent_options": {"claude-code": ["--model", "opus"]}
}
```

- `roots` adds directories to scan. `provider` must be `claude-code`,
  `codex`, or `agy`. Defaults are detected automatically:
  `~/.claude/projects` for Claude Code, `~/.codex/sessions` for
  Codex, and `~/.gemini/antigravity-cli/brain` for Antigravity (`agy`).
  `CODEX_HOME` adds `$CODEX_HOME/sessions` and `CLAUDE_CONFIG_DIR`
  adds `$CLAUDE_CONFIG_DIR/projects` as further default roots, when
  those directories exist; a directory already listed is not repeated.
  Set `disable_default_roots` to `true` to scan only the
  configured roots — this is also how a default root is removed, and
  it turns off the variable-derived ones too.
- Every path in `roots`, `memory_roots`, and `exclusions` must be
  absolute or start with `~/` (your home directory). Anything else,
  including `~user/`, stops Trailmark at startup with a message naming
  the field and the value. The file keeps `~/` as you wrote it.
- `exclusions` are matched on a path boundary. An
  exclusion applies both to source-log paths and to a session's
  recorded working directory (project exclusion). Excluded
  transcripts are never indexed, and applying an exclusion removes
  any already-derived index rows for it. Source logs are never
  modified. Paths are compared after resolving symlinks as far as the
  path exists, including links whose target is missing, so an
  exclusion keeps applying after a directory is deleted or unmounted.
- `agent_options` adds your own arguments to every command prepared for
  a harness (`claude-code`, `codex`, or `agy`): Resume, Fork, and Clean
  session, whether you open or copy it. Each entry is one argument, added
  at the end in this order. The default is none. Trailmark does not check
  what an option means, but the sheet shows the full command, and
  Settings lists the harnesses that have options. Do not use options that
  choose a conversation, such as `--resume`: they can contradict the one
  you selected. An entry with a control character prepares no command.
  The setting is edited in this file only.

Several windows, and hand edits, can share the file. A save applies
only what that window changed (entries it added to or removed from a
list, and single values it set) to the file as it is at that moment,
and the window takes the merged result. Each scan, and each load of
Memories, first picks up what changed in the file, exclusions included.
If the file cannot be parsed at that point, a save fails with an error
and leaves it untouched, and a scan goes on with the settings already
in memory. A symlinked `config.json` stays a symlink; its target is
replaced.

## What a scan removes

A scan removes a session from the index only when:

- its folder was listed and the log was not in it;
- nothing in the configuration reaches it any more, for example after
  its root is removed or default roots are disabled; or
- an exclusion covers its log path or recorded working directory. This
  also applies to sessions under a root or folder that is currently
  unavailable.

A root, folder, or link that cannot be read is reported, and the
sessions under it are kept. That includes a configured root whose
symlink target is missing, and a default root that was scanned before
and has disappeared; the latter stays listed in **Sources and
settings** until it returns or default roots are disabled. A default
folder that never existed is not reported. A root that comes from
`CODEX_HOME` or `CLAUDE_CONFIG_DIR` is dropped, with its sessions, when
Trailmark starts without that variable.

A root or link that cannot be followed to the end, for example through
a chain of links to an unmounted disk, is taken to lead where it did
last time, and those sessions are kept. Pointing it at another folder
that exists removes them. Roots are recorded as each one is scanned, so
this holds after a scan that was stopped early.

A link that leads out of a root is followed, and Trailmark remembers in
its index where it led. Deleting a log behind it, removing the link, or
removing the root removes those sessions; a link whose target is
missing keeps them and names the missing folder. Sessions that no root or link accounts for, such as
rows left by an earlier version, are removed only by a scan in which
every root, folder, and link could be read.

## Provider homes in prepared commands

Codex and Claude Code load settings, hooks, and MCP servers from their
home directory, so a command that sets `CODEX_HOME` or
`CLAUDE_CONFIG_DIR` decides which of those run when you paste it.
Trailmark therefore only names a home you chose:

1. the provider's default (`~/.codex`, `~/.claude`);
2. the home in that variable in Trailmark's own environment;
3. the parent of a configured root that is exactly `<home>/sessions`
   (Codex) or `<home>/projects` (Claude Code).

A session is matched to a home by where its log is stored
(`<home>/sessions`, or `<home>/projects/<project>`), comparing
resolved paths. A log nested deeper under a broader root, such as an
archive folder holding other people's logs, gets no variable.

The variable is set when the home is not the default, or when
Trailmark's environment points at a different home, for example:

```sh
cd -- /work/project && CODEX_HOME=/data/codex codex resume <id>
```

The exception is a Claude Code session in the default home while the
variable points elsewhere. Claude Code keeps its state (including MCP
servers and project settings) in `~/.claude.json` when
`CLAUDE_CONFIG_DIR` is unset, but in `~/.claude/.claude.json` when it
is set to `~/.claude`, so the variable is cleared rather than set:

```sh
cd -- /work/project && env -u CLAUDE_CONFIG_DIR claude --resume <id>
```

`env -u` is not part of POSIX, but GNU, BSD, and macOS all provide it.

Resume and Fork use all three cases; for the third, the sheet also says
that the command uses the settings, hooks, and MCP servers in that
directory. Clean session needs no history, so it uses only the first
two.

## Opening conversations

`Enter` on the sheet for Resume, Fork or Clean session opens it in tmux
if tmux 3.2 or newer is on the PATH, and `o` opens it in Trailmark's own
terminal. The agent is started without a shell, in the recorded folder,
with the arguments the sheet shows. It gets Trailmark's own `HOME`,
`CODEX_HOME` and `CLAUDE_CONFIG_DIR`, also when the tmux server was
started with others. Relative entries in `PATH` are not used.

Every other variable of an agent in tmux comes from the tmux server, as
for any window you open there. If the server was already running, a key
or a proxy that is set only in the shell you started Trailmark from does
not reach the agent. Use `o` for that, or give the variable to tmux with
`tmux set-environment -g NAME value`.

- **In tmux**, it opens in a window of the session named after the
  project's folder: the top of the Git checkout, or the folder itself.
  A session belongs to a project by the folder it was started in, so two
  projects of the same name get two sessions. The characters `.`, `:`,
  `#`, `;` and `\` become `_` in names.
- Trailmark uses the tmux server it runs in, or else the default one.
- If Trailmark starts the server, a wrapper that configures tmux when it
  starts the server itself will not have applied its look. Start your
  wrapper first if you want that.
- Several terminals on one tmux session show the same window. Opening a
  conversation from one of them therefore moves the others too.

**Is it already open?** Before Resume, Trailmark looks for the
conversation among the agents that are running:

- those it opened itself, on Linux and macOS, with and without tmux. Two
  copies with different data directories do not see each other's;
- on Linux, Claude Code and Antigravity conversations opened elsewhere,
  from what those programs leave behind while they run. They do not
  document it, so another version may leave nothing Trailmark knows;
- for Codex opened elsewhere, only that it runs in the same folder.

Fork and Clean session create conversations whose ID Trailmark does not
learn. If you resume one later while it is still open, only the last two
can tell. Trailmark never claims that a conversation is closed.

A review of past sessions (`b`) opens in the same way, but your
`agent_options` do not apply to it: an option can skip permission questions
or continue another conversation, and a review reads old text. The settings
of the harness itself still apply, such as its model.

## Memory roots

The Memories view (`m`) reads provider memory stores directly; they are
never added to the transcript index. Memory roots are derived, then
deduplicated by provider and canonical path, keeping only directories
that exist:

- Each effective Claude Code session root (a `projects` directory) is
  read for `*/memory` stores; a directory whose name is `memory`, or
  that directly contains Markdown notes, is read as a store itself,
  leaving out any Claude project folders in it.
- A whole Claude home (a root that directly contains a `projects`
  folder, not a symlink, holding Claude project folders) also reads
  `projects/*/memory` as project stores. Its own loose notes and topic
  folders are read as above, without entering `projects` or a project
  folder at any depth.
- Each effective Codex session root maps to its sibling `memories`
  directory (`~/.codex/sessions` → `~/.codex/memories`); a Codex home
  directory is accepted and its `memories/` subdirectory is used.
- `CLAUDE_CONFIG_DIR` adds `$CLAUDE_CONFIG_DIR/projects`, and
  `CODEX_HOME` adds `$CODEX_HOME/memories`.
- The `autoMemoryDirectory` value in user-level Claude settings
  (`$CLAUDE_CONFIG_DIR/settings.json`, or `~/.claude/settings.json`
  without the variable) is added as a direct Claude memory root. Only
  that one key is read from the settings file.
- `memory_roots` adds explicit extra roots with the same
  `{provider, path}` shape as `roots` (`claude-code` or `codex`). It is
  a separate key: session `roots` are not treated as memory roots
  beyond the derivation above.

**Sources and settings** (`,`) lists the effective memory roots under
**Memory roots**, each labelled *(derived)* or *(configured)*.
**Add memory root…** stores an absolute path in `memory_roots` (Tab
switches provider). Only configured roots can be removed (`d`); derived
roots come from the derivation above, so remove them by changing that
source or by adding an exclusion for the path. Exclusions apply to
memories by source path and by confidently known project; a
consolidated section evidencing several projects is hidden whole
when any of them is excluded, and so is a section referencing a
path-excluded rollout summary (its project evidence is never
read). A raw thread section takes its project from the rollout
summaries with the same thread ID in the same memory root, so it is
excluded with that project; if they disagree, or none has been read
(a path-excluded summary is not), it stays unknown. A section whose
project is unknown is
not claimed to be redacted by a project exclusion — exclude the
file or root instead.
Changes take effect on the next explicit `R` refresh in Memories.
Memory files are opened read-only with a 2 MiB per-file cap; larger
files show a visible truncated state and their readable prefix, ending
on a whole character.

## First-run indexing

Run `trailmark` normally on each machine. It scans that user's configured
local roots and builds its own local index; deploying the binary does not
copy another machine's session history or cache.

With no cached sessions and no saved indexing scope, Trailmark first asks
how much history to include: files modified in the last **7 days**, **30
days** (recommended), or **All history**. Enter saves the choice and starts
indexing; Esc leaves indexing for later. With a saved choice, an empty index
starts indexing using that scope.

`indexing_days` accepts `7`, `30`, or `0` (All history). An omitted setting
leaves existing installations with cached sessions on their previous
all-history behavior. The cutoff uses the source file's modification time,
which can change when files are copied or restored. It is not a filter on
recorded session dates. Older, unindexed files are deferred without parsing;
cached files remain available and continue to be checked for changes.
Exclusions still apply to cached sessions, and confirmed deletions are
still removed.

Change **Sources and settings** (`,`) → **Indexing scope** to expand coverage
and rescan. Narrowing the scope does not delete cached history. The `w`
selector filters the sessions already indexed; selecting All time there
does not override indexing scope or start indexing deferred files.

During an empty-index scan, a dedicated screen shows an animated
activity indicator, running file counts, elapsed time, and the current
source. Files are discovered while scanning, so the indicator does not
claim a percentage or an estimated finish time. Large individual logs can
take time even while the file counts remain unchanged.

Press **Esc** to stop indexing and browse sessions already saved. Completed
files remain cached; the interrupted file is checked again on the next
scan. **q** opens the normal quit confirmation. Cancelling or confirming
quit does not modify native session logs.

After completion, Trailmark opens the session list. If no sessions were
found, open **Sources and settings** (`,`) to check roots, add a missing
location, or choose **Rescan now**. Subsequent launches with cached sessions
open the list immediately and refresh in the background; **R** applies
pending new activity. There is no separate indexing command to run.

### How long will it take?

Large archives can take hours. The recorded development benchmark used
10,000 synthetic sessions totalling 1.19 GiB and took approximately 2 hours
18 minutes of CPU time for cold indexing, with a 2.9 GiB derived index.
Loading its cached list took 103 ms. This is a historical measurement on
an Intel Xeon E5-1620 v2, not elapsed-time guidance for every machine or a
re-measurement of the current build. Indexing has since become faster; an archive of that size has not been re-measured. See [benchmarks](benchmarks.md) for
the corpus, software baseline, and known limitations.

Choosing recent files reduces initial work when most logs are old, but
cannot guarantee a particular duration: a single recent file can be very
large. Later scans reuse unchanged indexed files. Indexing scope and
progress reporting do not improve the underlying parsing or SQLite write
throughput. No benchmark is available yet for the new scoped first run.

## Terminal appearance

Trailmark offers four color themes: **Green** (the original default),
**Blue**, **Amber**, and **Monokai**. Press `,` from the session list or Memories, select **Theme**,
and press Enter to choose one. Enter saves and applies the choice; Esc
cancels. The choice persists in Trailmark's config as `"theme": "green"`,
`"blue"`, `"amber"`, or `"monokai"`. Missing or unrecognized values use Green.

Monokai uses a pure black main background in dark mode and pure white in
light mode, with vivid accents and distinct selected/raised surfaces.

Each theme has dark and light variants. Trailmark asks the terminal for
its background color and chooses the matching variant, falling back to
dark when the terminal does not answer. Theme changes apply immediately
without rescanning sessions. If saving fails, the existing theme remains
active and settings reports the error. No theme CLI flag is needed.

Set `NO_COLOR=1` to disable application colors. `TERM=dumb` also
disables colors. Selection markers, labels, spacing, and separators
remain available without color. Terminals with limited color support
may approximate the palette's true-color values.

For `TERM=xterm-kitty`, Trailmark uses a conservative xterm rendering
profile inside the application. Older Kitty versions ignore the repeat
character sequence used to compress spaces, which can shift columns
and overlap text. The compatibility profile avoids that sequence while
retaining color support; it does not change the shell's environment or
terminal configuration.

## Copying

Trailmark copies with the first helper that works, trying `wl-copy`,
`xclip`, `xsel`, `pbcopy` and `clip.exe`. When none does, for example
in an SSH session without a display, it sends the text to your
terminal's clipboard with the OSC 52 escape sequence and keeps it on
screen for manual selection. The terminal does not reply, so Trailmark
reports the text as sent, not copied. Not every terminal supports
OSC 52, and some ask first or turn it off by default.

Text over 74,994 bytes is not sent: its sequence would exceed the
100,000 bytes that hterm accepts.

Inside tmux, applications may not set the clipboard by default. Add
this to `~/.tmux.conf`; the outer terminal must support OSC 52 too:

```
set -g set-clipboard on
```

## Derived data

The index lives at `$XDG_DATA_HOME/trailmark/index.db` (usually
`~/.local/share/trailmark/index.db`); `TRAILMARK_DATA_DIR` overrides
the data directory. The directory is created `0700` and the database
file, with its `-wal` and `-shm` sidecars, `0600`; files left readable by
an earlier version are restricted at the next start. A relative data
directory is taken from the directory Trailmark is started in. Several
copies can start at once. A copy that finds the index locked for more
than a few seconds, as during the upgrade below, ends and says to start
it again once the other has opened. An index written by an earlier build is
upgraded once, on first open, from the text it already holds; no source
log is read again. A large index can take a while to upgrade, and
Trailmark says so before the interface appears. If the upgrade fails, for example on
a full disk, the error explains how to recover. An index written by a
newer build than the one you run is not opened. Do not go back to
an earlier build on an upgraded index: delete the data directory
first.

**Sources and settings** (`,`) shows the index path and **Database size**
in B, KiB, MiB, or GiB. The size sums the current database file and any
SQLite WAL/shared-memory sidecars, so it includes pending writes. It is
refreshed when settings opens or reloads after a scan or cache operation.
If the database cannot be inspected, the size is shown as unavailable;
reading the size does not checkpoint or modify the database.

The index is a rebuildable cache of excerpted transcript text and is
as sensitive as the logs it derives from. Deleting the data
directory clears it completely; source logs and configuration are
untouched, and the next launch rebuilds the index from sources that
remain included. Clearing is a cache reset, not forensic erasure.

**Clear cache…** in Sources and settings removes the derived data and
then compacts the database (`VACUUM` and a write-ahead log
checkpoint), so **Database size** drops. It runs in the background:
settings can be read and closed meanwhile, but not changed. If the
data was removed but the file could not be compacted, for example
because the disk is full, settings says so.

### Launch files

Opening a conversation writes a small file to `launches/` in the data
directory, readable only by you (`0600`). It holds what to start: the
harness, session ID, folder, arguments and the three variables above, but
no text of the conversation. While the agent runs the file is locked, which is how
Trailmark knows that the conversation is open. Files of agents that have
ended are deleted after a day, the next time something is opened. Clear
cache leaves them alone. Do not delete the data directory while an agent
opened by Trailmark is running: the conversation would no longer count as
open.

### Reviews

Reviews of past sessions are not in the data directory, but beside it: in
a folder with `-reviews` added to its name, usually
`~/.local/share/trailmark-reviews/`. So your findings stay when you delete
the data directory or clear the cache. Its folders are `0700` and its files
`0600`.

- `open/` holds one folder for each review that is not finished, with the
  text of the sessions to read. It is deleted when the review is finished
  and its agent has ended, or 14 days after its last change.
- `projects/` holds one folder for each project: a Markdown file for each
  finished review with the findings and your marks, and what Trailmark
  needs to know what was read. The name of the folder is a hash, and the
  findings file names the project. The sheet shows the path of the last one.

To delete the findings of a project, delete its folder in `projects/`. The
next review of that project then reads everything. To delete all reviews,
delete the whole `-reviews` folder while no review is running. Excluding a
project from the index does not delete its reviews.

If the folder would be inside the project, or one of its worktrees, Trailmark
offers no review, so that session text cannot be committed by accident. Set
`TRAILMARK_DATA_DIR` to a folder outside it. [The guide](session-review.md) says
how a review works.

## Missing Claude Code sessions

Choose **All projects**, **Claude Code** in the harness selector (`h`),
and **All time** in the time selector (`w`) to distinguish filtering from
missing source files. Source settings (`,`) show the scanned roots and
scan status. If Claude Code uses another configuration directory, add its
`projects` directory as a `claude-code` root.

Trailmark reads surviving transcript files under its configured roots.
Claude's `history.jsonl` contains prompt-history references, not complete
conversations; a reference there does not mean its transcript still exists.
Trailmark cannot reconstruct an absent conversation from that history.
Its derived index is not a transcript backup. Claude Code documents a
[30-day transcript retention setting](https://code.claude.com/docs/en/sessions#where-transcripts-are-stored),
`cleanupPeriodDays`. Provider cleanup can therefore remove history before
Trailmark scans it; Trailmark does not change provider retention settings.

Unrelated JSONL files, such as plugin telemetry inside a project directory,
must not become session cards. Files confidently identified as non-session
data are ignored, and any previously cached cards for them are removed on
rescan. Confirmed removals update the open list and selector counts immediately;
`R` is needed only to apply pending additions or ordering changes. Empty,
malformed, or incomplete files remain conservatively handled
so a damaged genuine log is not discarded solely for failing to parse.
