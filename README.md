# Trailmark

A local, keyboard-first TUI for remembering recent coding-agent work, browsing what your agents saved to memory, and deciding how to continue.

See what you worked on over the last few days, recognize each session's purpose and project path, and decide whether to resume it, fork it, or start a clean session in that area. Press `m` to browse the memories Claude Code and Codex have saved — read-only, searchable, and clearly a separate mode from the session list.

![Trailmark in action: browsing recent coding sessions, filtering by harness, searching a transcript, and preparing a resume command](docs/media/showcase.gif)

*Recorded from the application using fictional sessions. [Recreate the demo](tapes/README.md).*

**Status:** MVP implemented (Phases 1–5) — recent-work overview, continuation preparation and copying, transcript reading, content search, and sources/settings with the full derived-data lifecycle — plus read-only browsing and search of Claude Code and Codex memory stores. Performance measurements are in [docs/benchmarks.md](docs/benchmarks.md) and scripted validation in [docs/validation.md](docs/validation.md). The project name has not been cleared.

## Install

Download the binary for your platform from the [latest release](https://github.com/juanrubio/trailmark/releases/latest), verify it against the release's `SHA256SUMS`, make it executable if needed, put it on your PATH as `trailmark`, and run `trailmark --version` to confirm. Release binaries are standalone and do not require Go. Trailmark needs an interactive terminal; it reads native session logs and memory files on this machine only — source logs and memory files are never modified. Other platforms can build from source with the Go version declared in `go.mod` (see [Development](#development)).

## Core workflows

- **Remember recent work:** scan a seven-day overview across projects and agents without having to enter a search query.
- **Choose how to continue:** compare a session's purpose, directory, and latest context before choosing resume, fork, or a clean session.
- **Inspect when needed:** open the transcript or search its contents to resolve a question. This is a secondary MVP workflow.
- **Browse saved memories:** press `m` to open the read-only Memories view for Claude Code and Codex memory stores, with filters, full-text search, rendered/raw Markdown, and explicit `R` refresh.

## First release

- Linux first, with macOS release binaries; native Claude Code, Codex, and Antigravity (`agy`) session logs, plus Claude Code and Codex memory stores.
- Choose how much history to index on first launch, then follow a dedicated progress screen. Press Esc to stop and browse sessions already saved; later launches open cached sessions immediately while refreshing in the background.
- Launch `trailmark` into the last seven days of the project you are in — when it has recorded sessions — grouped by day and ordered by last session activity; launched elsewhere it shows all projects. If that scope is empty, automatically try 30 days, then All time, to show available history. `p` switches scope at any time.
- Use the time selector to show Today, 3 days, 7 days, 30 days, or All time. An explicit time choice stays fixed; otherwise choosing a project or harness automatically finds the smallest populated window from 7 days, 30 days, and All time. The seven-day default does not limit retained history.
- Choose Green, Blue, Amber, or Monokai in settings (`,` → Theme); the choice is saved and adapts to light/dark terminals.
- Keep the launch interface to `trailmark`, `--help`, and `--version`; normal operations live inside the TUI.
- Scan compact session cards that give purpose and project/path visual priority, with an adjacent overview where space permits.
- Switch between all projects and the current project while keeping repository and worktree context visible.
- Filter by harness with `h`: All harnesses, Codex, Claude Code, or Antigravity. Combine it with time and project filters; the same scope applies to transcript-content search.
- Show a purpose label from the native title or a clearly labeled request excerpt, plus the latest substantive exchange. An agent's completion claim is not proof of success.
- Inspect recorded models, reasoning effort, Git context, token usage, and latest-turn outcome in the Overview. Press `e` with Overview focused to expand recorded file and command activity; missing provider data is explicitly unavailable.
- Present resume, fork, and clean-session choices with their history behavior and exact target directory. The first release prepares/copies validated native commands where supported; it does not launch agents.
- Read transcripts, search their contents with matching snippets and passage navigation, and explicitly copy selected context with its source reference.
- Press `m` for a read-only Memories view of Claude Code and Codex memory stores: notes and consolidated sections by default, with harness/project/category filters, content search with source locations, rendered Markdown (`v` toggles raw source), source status (`i`), and explicit `R` refresh. Memory files are never modified, project scope is labelled Unknown/global rather than guessed, and extra locations are added with the `memory_roots` config key or in settings.
- Keep source logs read-only and session data on-device, with exclusion controls, cache clearing, and visible indexing status.

Next enhancements include bookmarks, personal labels, previewable Markdown context export, and related-session navigation. Semantic search, generated summaries, and additional adapters are deferred until the recent-work overview is validated. Future adapters may include GitHub Copilot CLI, Muse Code, Pi, and OpenCode.

## First-run indexing and speed

The first launch builds a local index of your Claude Code and Codex logs.
Choose files modified in the **last 7 days**, **last 30 days** (recommended),
or **all history**. You can expand this later under **Sources and settings**
(`,`) → **Indexing scope**. The cutoff uses the log file's modification time,
not dates inside the conversation. It skips older files that have never
been indexed; sessions already cached remain available and are refreshed.
The `w` time filter changes what you see, not what gets indexed.

**A large archive can take hours to index.** A development benchmark of
10,000 synthetic sessions (1.19 GiB of logs) recorded approximately
**2 hours 18 minutes of CPU time**, producing a **2.9 GiB index**. Opening
the cached list of those sessions took **103 ms**. These are historical
measurements on one machine, not a wall-clock estimate for your collection
or a fresh benchmark of this release. Indexing has since become faster; an archive of that size has not been re-measured. Log size, message count, disk speed,
and CPU matter more than session count alone. See the
[benchmark setup and limitations](docs/benchmarks.md).

Start with recent files to avoid parsing an entire archive. A large recent
log can still take time: the progress screen remains animated while a file
is being processed, even if the counts are unchanged. **Esc** stops the
scan and opens sessions already saved; the next scan reuses completed,
unchanged files and retries the interrupted file. Source logs stay read-only.
The new progress screen and scope options make indexing controllable;
they do not speed up parsing or database writes for files you include.

## Requirements

- [Market Requirements Document](MRD.md)
- [Product Requirements Document](PRD.md)
- [TUI experience and wireframes](UX.md)
- [Visual specification](UX.md#8-visual-and-state-rules) — mockup colors, session selection, separators, spacing, and terminal adaptations; [visual acceptance criteria](PRD.md#visual-acceptance).
- [Interactive TUI concept](docs/mockups/index.html) — open locally in a browser; fictional sessions, with no connection to real logs or agents.
- [Browser interface plan](docs/web-interface-plan.md) — deferred proposal for HTML pages served by Trailmark; not implemented.
- [Memory browser plan](docs/memory-browser-plan.md) — design record for the implemented read-only browsing and search of Claude Code and Codex memories within Trailmark.

## Technology direction

Go, using the Charm TUI stack described in the PRD: Bubble Tea v2, Bubbles, and Lip Gloss v2, with Glamour for rendered memory Markdown. Cobra handles the minimal launch interface.

## Development

`make check` runs vet and tests; `make build` builds `./trailmark`. Provider contracts are recorded in [docs/providers.md](docs/providers.md), and configuration and data locations in [docs/configuration.md](docs/configuration.md).

The README animation is recorded with [VHS](https://github.com/charmbracelet/vhs). Its [tape and fixture generator](tapes/README.md) run the normal application in an isolated temporary workspace.

## Contributing — humans and AI tools welcome

Trailmark itself was built with AI assistance, and contributions made that way are welcome here. Point your coding agent — or yourself — at [AGENTS.md](AGENTS.md): it has the map of the repo, how to build and verify, and the few rules that aren't obvious from the code. Contributions are judged on the change itself: specs respected, `make check` green. For anything bigger than a small fix, an issue first saves everyone time; [CONTRIBUTING.md](CONTRIBUTING.md) walks through the loop.

## License

[MIT](LICENSE).
