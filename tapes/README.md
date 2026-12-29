# README showcase

`showcase.tape` records the actual Trailmark TUI: recent-work navigation,
an overview in full screen, a search across sessions opened at its match,
finding a project by typing, the sheet that says where a session would open,
the sheet for a review of past sessions, the tmux screen, and the Memories view. The green theme and terminal GIF format match the
visual tour used in Boardwalk's README.

## Recreate

Install Go (the version required by `go.mod`), Python 3, tmux,
[VHS](https://github.com/charmbracelet/vhs), `ttyd`, and `ffmpeg`, and make
them available on PATH. The tape uses DejaVu Sans Mono. VHS also needs its
supported Chromium browser setup. The initial recording used VHS 0.10.0.

From the repository root:

```sh
./tapes/record-showcase.sh
```

The script builds the current source into a temporary directory, generates
seven fictional native sessions and a few memory notes, validates the tape, and writes
`docs/media/showcase.gif`. It removes the temporary executable, logs,
configuration, and database when finished. Run the wrapper rather than the
tape directly: the tape expects the isolated launcher supplied by the script.

The recorded process has a temporary HOME and explicit Trailmark config/data
directories, and the variables that could lead to the recorder's own sessions
or memories (`CODEX_HOME`, `CLAUDE_CONFIG_DIR`) are cleared. Default discovery
roots are disabled; only the generated Codex, Claude Code, and Antigravity
roots are scanned. Titles, paths, requests, replies, notes, models, usage
counters, and test results are synthetic. Dates are relative to the
recording time so the seven-day overview remains populated on future runs.
No application-specific demo flag or alternate renderer is used.

The tour shows the sheets for a resume and for a review of past sessions, but
neither opens nor copies them, so no review folder is written. The
tmux screen shows a private server, started by `seed-tmux.sh` in the
temporary directory: its windows run a program that only waits, under
fictional names. The recorder's own tmux server is never asked. The tour does
not invoke an agent or access the recorder's real session index. VHS itself
retains its normal environment for browser/cache access.

## Review before committing

Open the generated GIF and inspect the overview, search results, transcript
match, project selector, both sheets, tmux screen, and memory note. Check that text is legible,
there is no clipping or shell-setup flash, the opening frame contains data,
and the final overview gives the loop a natural return point. The recording
uses 1440×900 pixels at 12 fps; keep the media small enough for the README.

The fixture generator and tape are recording assets, not benchmark or live
provider-compatibility evidence. Synthetic agent completion claims in the
animation do not describe work actually performed on those fictional projects.
