# Contributing to Trailmark — notes for AI agents and humans

Welcome. AI coding agents are first-class contributors here: this
codebase was itself built with AI assistance, and more of it is
welcome. Contributions are judged by the change — does it respect the
specs, do the tests pass — whoever or whatever authored them. This
file is the front door: how to build, where things live, and the few
rules that aren't obvious from the code.

## Build & verify

Go version is pinned in [go.mod](go.mod) (currently 1.27.2). Three
commands cover almost everything:

```sh
make build            # build ./trailmark
make check            # go vet + full test suite
make run ARGS="--help"  # run without building
```

Everything needed to verify a change runs offline. Tests use synthetic
fixtures (`internal/adapter/*/testdata`, `internal/memory/testdata`),
never real session logs — so `make check` is the whole bar, and it
must be green before a change is done. Install tmux 3.2 or newer for it:
without tmux, the tests that open windows are skipped. `make check` is
also what CI runs. Running the TUI itself needs an interactive terminal, and local
agent logs to be interesting; the tests need neither.

## Map of the repo

- `cmd/trailmark/` — entrypoint. Thin by design; keep it that way.
  `cmd/trailmark-bench/` is the indexing benchmark binary, and
  `cmd/trailmark-review-trial/` prepares a review of a made-up project
  to try the review skill on.
- `internal/cli/` — the minimal launch interface: `trailmark`,
  `--help`, and `--version` only. Operations live in the TUI.
- `internal/tui/` — the Bubble Tea app: recent-work list, transcript
  reading and search, continuation choices, the review sheet, the
  Memories view.
- `internal/adapter/` — read-only per-harness parsers
  (`claudecode/`, `codex/`, `agy/`) behind the adapter contract in
  `adapter.go`.
- `internal/model/` — the normalized session view shared by all
  providers.
- `internal/scan/`, `internal/index/` — discovery of native logs
  under configured roots, and the derived on-device SQLite index.
- `internal/memory/` — discovery and parsing of read-only provider
  memory stores.
- `internal/markdown/` — lays out Markdown as styled rows that remember
  their place in the source. It knows nothing of sessions or themes,
  and may hide only the marks; its fuzz test checks that.
- `internal/continuation/` — prepares native resume/fork/clean-session
  commands, as text to copy and as arguments to start; it runs nothing.
- `internal/project/` — which folders belong to one project: a Git
  repository with its worktrees, or one folder.
- `internal/review/` — prepares past sessions for the user's own agent to
  review, checks and saves its findings, and remembers what was read
  ([design](docs/session-review-design.md)). Its `reviewtest/` writes the
  made-up project and its logs.
- `skills/` — the instructions Trailmark gives to that agent. They are
  built into the program, so a change here needs a new build and a new
  trial by hand in a real harness.
- `internal/launch/` — opens a prepared command: the supervisor (a
  second copy of Trailmark that starts the agent and waits for it), the
  launch files, and what is known about conversations already open.
- `internal/tmux/` — the few tmux commands Trailmark runs. Its
  `tmuxtest/` gives tests a private server.
- `internal/config/`, `internal/clipboard/`, `internal/termtext/`,
  `internal/bench/` — user config and data locations, clipboard
  copying, removal of terminal codes from log text, and the
  synthetic-corpus benchmark generator.
- [PRD.md](PRD.md) — product requirements, including the visual
  acceptance criteria. [MRD.md](MRD.md) is the market rationale;
  [UX.md](UX.md) is the normative TUI experience, with visual and
  state rules in §8.
- `docs/` — [providers.md](docs/providers.md) (the adapter contract),
  [configuration.md](docs/configuration.md),
  [benchmarks.md](docs/benchmarks.md),
  [validation.md](docs/validation.md),
  [tmux-design.md](docs/tmux-design.md) (opening conversations),
  [session-review.md](docs/session-review.md) (the guide to reviewing
  past sessions) and its
  [design](docs/session-review-design.md),
  [memory-browser-plan.md](docs/memory-browser-plan.md), and
  [web-interface-plan.md](docs/web-interface-plan.md) (a deferred
  proposal, not implemented).
- `tapes/` — VHS demo scripts; see [tapes/README.md](tapes/README.md).

## Rules that aren't obvious from the code

- **Source logs and memory files are never modified.** Adapters are
  read-only, always. Trailmark writes only its own config, derived
  index, launch files and reviews (see
  [docs/configuration.md](docs/configuration.md)).
- **Everything stays on-device.** No network features. Source text is
  stripped of terminal control and escape sequences before rendering
  (`sanitizeText` in `internal/tui/sanitize.go`, or `oneLine` there
  for single-line fields); keep new rendering paths behind the same
  sanitization.
- **Fixtures are always synthetic.** Real session logs and memory
  files are personal data — never commit real ones, and never point
  tests or tapes at them. Demo data is fictional, generated in an
  isolated temporary workspace ([tapes/README.md](tapes/README.md)).
- **The launch surface stays minimal.** `trailmark`, `--help`, and
  `--version`; everything else is a TUI operation. The hidden argument
  in `internal/launch` is for Trailmark's own second copy, not for users.
- **An agent starts only when the user confirms it on the sheet**, from
  the same arguments as the command shown there, and without a shell.
  Folder names and session IDs come from logs: never put them where
  tmux or a shell expands them ([docs/tmux-design.md](docs/tmux-design.md)
  §10). Only `tmux` itself is run, never a wrapper around it.
- **Tests never reach the user's tmux server or harnesses.** Use
  `tmuxtest` and fake programs in a temporary folder.
- **The docs are the contract.** Read the relevant parts of
  [PRD.md](PRD.md), [UX.md](UX.md), and
  [docs/providers.md](docs/providers.md) before changing behaviour,
  and update the relevant doc in the same PR when behaviour changes.
- **Visual tests assert structure, not snapshots.**
  `internal/tui/visual_test.go` checks frame dimensions, separators,
  and selection/theme behaviour against handwritten expectations.
  When a rendering change is intended, update those expectations
  deliberately and eyeball the result
  (`go test ./internal/tui/ -run TestVisual`). Never weaken an
  assertion just to make a red test green.
- **Performance is measured.** Indexing large archives is benchmarked
  ([docs/benchmarks.md](docs/benchmarks.md), `internal/bench`). Don't
  add per-item work to the scan/index paths without checking the
  benchmark impact.
- **Commit subjects are plain imperative sentences** — e.g. "Add
  read-only Memories browser for Claude Code and Codex". See
  `git log` for the local style.
- **Version stamp.** Release builds pass
  `-ldflags "-X github.com/juanrubio/trailmark/internal/cli.Version=<tag>"`;
  plain builds report `dev`. Don't hardcode a version anywhere.

## Good first contributions

The most natural extension is a new read-only harness adapter:
[README.md](README.md) names GitHub Copilot CLI, Muse Code, Pi,
and OpenCode as future candidates, and
[docs/providers.md](docs/providers.md) is the contract an adapter
follows, with the `claudecode` and `codex` packages as working
examples. Bookmarks, personal labels, and previewable Markdown
context export are listed there as next enhancements too. For
anything bigger than a small fix, file or claim an issue first so the
shape can be agreed before code is written. The full contribution
loop is in [CONTRIBUTING.md](CONTRIBUTING.md).
