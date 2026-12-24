#!/usr/bin/env bash
# Start a private tmux server with fictional windows. TMUX_TMPDIR must
# name a folder in the recording workspace, which is the argument.
set -euo pipefail
demo_dir=$1
[[ "${TMUX_TMPDIR:-}" == "$demo_dir"/* && -d "$TMUX_TMPDIR" ]] || { echo "TMUX_TMPDIR is not in $demo_dir" >&2; exit 1; }

# Trailmark only looks whether these exist. They do nothing.
for harness in claude codex agy; do
  printf '#!/bin/sh\nexit 0\n' > "$demo_dir/bin/$harness"
  chmod +x "$demo_dir/bin/$harness"
done

# A process that waits, under the name of the program it stands for.
window() { # new-session|new-window, session, project, name
  local where=(-t "$2:")
  [[ $1 == new-session ]] && where=(-s "$2" -x 120 -y 40)
  tmux -f /dev/null "$1" -d "${where[@]}" -c "$demo_dir/projects/$3" -P -F '#{pane_pid}' \
    "exec -a $4 python3 -c 'import time; time.sleep(900)'"
}
export SHELL=/bin/bash
window new-session atlas atlas nvim > /dev/null
claude=$(window new-session fieldnotes fieldnotes claude)
window new-window fieldnotes fieldnotes npm > /dev/null
window new-session harbor harbor zsh > /dev/null

# What Claude Code keeps while a conversation is open, for one of them.
sleep 0.5
log=$(grep -l "Simplify the first-run checklist" "$demo_dir"/.claude/projects/*/*.jsonl)
mkdir -p "$demo_dir/.claude/sessions"
printf '{"pid":%d,"sessionId":"%s","procStart":"%s"}\n' "$claude" "$(basename "$log" .jsonl)" \
  "$(sed 's/.*) //' "/proc/$claude/stat" | cut -d ' ' -f 20)" > "$demo_dir/.claude/sessions/$claude.json"
