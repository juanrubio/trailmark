# Trailmark

A local, keyboard-first TUI for remembering recent coding-agent work, browsing what your agents saved to memory, and opening it again.

See what you worked on over the last few days, recognize each session's purpose and project path, and resume it, fork it, or start a clean session in that area, in tmux or in the same terminal. Works with Claude Code, Codex, and Antigravity (`agy`). Press `m` to browse the memories Claude Code and Codex have saved — read-only, searchable, and clearly a separate mode from the session list.

![Trailmark in action: browsing recent coding sessions, searching all of them and opening a match, finding a project by typing, choosing where to resume a session, preparing a review of past sessions, and reading saved memories](docs/media/showcase.gif)

*Recorded from the application using fictional sessions and memories. [Recreate the demo](tapes/README.md).*

**Status:** the MVP is complete (Phases 1–5) — recent-work overview, continuing sessions, transcript reading, content search, and sources/settings with the full derived-data lifecycle — plus Antigravity sessions and read-only browsing and search of Claude Code and Codex memory stores. Performance measurements are in [docs/benchmarks.md](docs/benchmarks.md) and scripted validation in [docs/validation.md](docs/validation.md). The project name has not been cleared.

## Install

Download the binary for your platform from the [latest release](https://github.com/juanrubio/trailmark/releases/latest), verify it against the release's `SHA256SUMS`, make it executable if needed, put it on your PATH as `trailmark`, and run `trailmark --version` to confirm. Release binaries are standalone and do not require Go. Trailmark needs an interactive terminal; it reads native session logs and memory files on this machine only — source logs and memory files are never modified. Other platforms can build from source with the Go version declared in `go.mod` (see [Development](#development)).

### Upgrading

Close every open Trailmark window before starting a new version. The first start may convert the index, which needs free disk space of about the index's own size, and then reads your logs again. Do not open a converted index with an older version: to go back, first delete the index file (its path is shown under `,`), and the older version builds a new one. Your logs and memory files are not touched either way.

## Core workflows

- **Remember recent work:** scan a seven-day overview across projects and agents without having to enter a search query.
- **Find a project:** press `p` and type part of its name or path. A repository's directories and worktrees are grouped under it.
- **Choose how to continue:** compare a session's purpose, directory, and latest context before choosing resume, fork, or a clean session. `Enter` then opens it in a tmux session named after the project, `o` in this terminal, and `c` copies the command.
- **Inspect when needed:** press `t` to read a transcript with its Markdown formatted, or `s` to search the text of every session in scope and open a result at its match.
- **Look back:** press `b`, and your own agent reads the past sessions of the project and lists what they show together: instructions you repeat, loose ends, decisions that no file explains. See [the guide](docs/session-review.md).
- **Browse saved memories:** press `m` to open the read-only Memories view for Claude Code and Codex memory stores, with filters, full-text search, formatted Markdown, and explicit `R` refresh.

### Main keys

| Key | Action |
| --- | --- |
| `↑` `↓` or `j` `k`, `Enter` | Select a session, open its overview; `Enter` again reads it in full screen |
| `p`, `w`, `h` | Choose project, time window, harness |
| `/` | Filter the list; in an overview or transcript, find text in it |
| `s` | Search the text of all sessions in scope |
| `t` | Read the transcript; `[` and `]` move between matches |
| `v` | Switch between formatted text and its source |
| `r`, `f`, `n` | Resume, fork, or start a clean session: open it or copy the command |
| `b` | Review the past sessions of the project with your own agent |
| `x` | See what runs in tmux, and attach to it |
| `c` | Copy a directory, message, or other context |
| `m` | Switch between sessions and memories |
| `R`, `,` | Refresh; sources and settings |
| `?`, `q` | Help for the current view; quit |

[UX.md](UX.md#6-navigation-and-keyboard-contract) has the complete list.

## Features

**Sessions**

- Native Claude Code, Codex, and Antigravity session logs, on Linux first, with macOS release binaries. Antigravity has no command-line fork, so only resume and clean session are offered for it.
- Launch `trailmark` into the last seven days of the project you are in — when it has recorded sessions — grouped by day and ordered by last session activity; launched elsewhere it shows all projects. If that scope is empty, it automatically tries 30 days, then All time, to show available history.
- Use the time selector to show Today, 3 days, 7 days, 30 days, or All time. An explicit time choice stays fixed; otherwise choosing a project or harness automatically finds the smallest populated window from 7 days, 30 days, and All time. The seven-day default does not limit retained history.
- Session cards give purpose and project/path visual priority, with an adjacent overview where space permits. The purpose is the native title or a clearly labeled request excerpt, followed by the latest substantive exchange. An agent's completion claim is not proof of success.
- The overview shows recorded models, reasoning effort, Git context, token usage, and latest-turn outcome. Press `e` with Overview focused to expand recorded file and command activity; missing provider data is explicitly unavailable.
- When a list filter finds nothing in the current scope but matches elsewhere, `Tab` widens the scope to show those sessions.

**Reading**

- Agent replies and memories are formatted: headings, lists, tables, links and code with syntax colors. Your own messages keep every character you typed. `v` switches to the source and back, and copying always copies the source.
- On a wide terminal, `Enter` in the right pane shows an overview or a memory in full screen, and `Esc` returns to two panes at the same place.

**Search**

- Search runs over conversation and tool text within the current project, time, and harness scope, and lists the best-matching sessions with highlighted snippets. A word also matches longer words that start with it (`deploy` finds *deployment*); quotes find an exact phrase.
- Symbols such as `->`, emoji, and text in scripts without spaces between words, such as Chinese and Japanese, are found anywhere in a message.

**Continuing work**

- Resume, fork, and clean-session choices state their history behavior, exact target directory and full command. Nothing starts until you confirm it there.
- With tmux 3.2 or newer, a conversation opens in a new window of the project's tmux session, which is created if needed. A session of the same name for another folder is left alone: the next free name is used. Without tmux, or with `o`, it opens in Trailmark's own terminal. Either way you are back in Trailmark, in the same place, when you leave the agent.
- If the conversation is already open, Trailmark says so, and offers to go to its tmux window or to fork it. This covers what Trailmark opened, and on Linux also Claude Code and Antigravity conversations opened elsewhere. For Codex it can only tell that it runs in the same folder. See [the limits](docs/configuration.md#opening-conversations).
- `x` lists the tmux sessions, their windows, and the conversations open in them. `Enter` attaches.
- Add your own options to every command of a harness with [`agent_options`](docs/configuration.md#configuration).
- Copy selected context together with its source reference.

**Reviewing past sessions**

- `b` prepares what is new in the sessions of a project, of all harnesses, and starts Claude Code, Codex or Antigravity on it, with instructions that come with Trailmark. The agent checks each point against the project as it is today and shows at most 12 findings with their sources, for you to mark.
- You see first how much will be read and whose provider it goes to. Trailmark checks the quotes, keeps your findings, and gives the next review only what is new. [The guide](docs/session-review.md) says what is read, where it is kept, and how to delete it.

**Memories**

- Notes and consolidated sections by default, with harness, project, and category filters, content search with source locations, formatted Markdown (`v` shows the source with line numbers), and source status (`i`). Project scope is labelled Unknown/global rather than guessed, and extra locations are added with the `memory_roots` config key or in settings.

**Privacy and settings**

- Source logs and memory files are read-only and session data stays on-device, with exclusion controls, cache clearing, and visible indexing status. Trailmark has no network features. An agent that you open sends what it reads to its own provider, also in a review.
- When a log folder is temporarily missing or unreadable, its sessions stay listed and the folder is named.
- Choose Green, Blue, Amber, or Monokai in settings (`,` → Theme); the choice is saved and adapts to light/dark terminals.
- The launch interface is `trailmark`, `--help`, and `--version`; everything else lives inside the TUI.

Next enhancements include bookmarks, personal labels, previewable Markdown context export, and related-session navigation. Semantic search, generated summaries, and additional adapters are deferred until the recent-work overview is validated. Future adapters may include GitHub Copilot CLI, Muse Code, Pi, and OpenCode.

## First-run indexing and speed

The first launch builds a local index of your session logs.
Choose files modified in the **last 7 days**, **last 30 days** (recommended),
or **all history**. You can expand this later under **Sources and settings**
(`,`) → **Indexing scope**. The cutoff uses the log file's modification time,
not dates inside the conversation. It skips older files that have never
been indexed; sessions already cached remain available and are refreshed.
The `w` time filter changes what you see, not what gets indexed.

**A large archive takes a while to index.** In a benchmark with 10,000
synthetic sessions (1.42 GiB of logs), the first scan took about
**9 minutes** and produced a **3.4 GiB index**; the next scan, with nothing
changed, took about a second. Opening the cached list of those sessions took
under 0.1 seconds. This is one measurement on one machine that was busy with
other work, not an estimate for your collection: log size, message count,
disk speed, and CPU matter more than session count alone. Searching a very
common word across all of those sessions took 8 to 10 seconds; the project,
time, and harness scope narrows what is searched. See the
[benchmark setup and limitations](docs/benchmarks.md).

Start with recent files to avoid parsing an entire archive. A large recent
log can still take time: the progress screen remains animated while a file
is being processed, even if the counts are unchanged. **Esc** stops the
scan and opens sessions already saved; the next scan reuses completed,
unchanged files and retries the interrupted file. Source logs stay read-only.

## Requirements

- [Market Requirements Document](MRD.md)
- [Product Requirements Document](PRD.md)
- [TUI experience and wireframes](UX.md)
- [Visual specification](UX.md#8-visual-and-state-rules) — mockup colors, session selection, separators, spacing, and terminal adaptations; [visual acceptance criteria](PRD.md#visual-acceptance).
- [Interactive TUI concept](docs/mockups/index.html) — open locally in a browser; fictional sessions, with no connection to real logs or agents.
- [Browser interface plan](docs/web-interface-plan.md) — deferred proposal for HTML pages served by Trailmark; not implemented.
- [Memory browser plan](docs/memory-browser-plan.md) — design record for the implemented read-only browsing and search of Claude Code and Codex memories within Trailmark.

## Technology direction

Go, using the Charm TUI stack described in the PRD: Bubble Tea v2, Bubbles, and Lip Gloss v2, with goldmark and chroma behind a Markdown renderer of its own. Cobra handles the minimal launch interface.

## Development

`make check` runs vet and tests; `make build` builds `./trailmark`. Provider contracts are recorded in [docs/providers.md](docs/providers.md), and configuration and data locations in [docs/configuration.md](docs/configuration.md).

The README animation is recorded with [VHS](https://github.com/charmbracelet/vhs). Its [tape and fixture generator](tapes/README.md) run the normal application in an isolated temporary workspace.

## Contributing — humans and AI tools welcome

Trailmark itself was built with AI assistance, and contributions made that way are welcome here. Point your coding agent — or yourself — at [AGENTS.md](AGENTS.md): it has the map of the repo, how to build and verify, and the few rules that aren't obvious from the code. Contributions are judged on the change itself: specs respected, `make check` green. For anything bigger than a small fix, an issue first saves everyone time; [CONTRIBUTING.md](CONTRIBUTING.md) walks through the loop.

## License

[MIT](LICENSE).
