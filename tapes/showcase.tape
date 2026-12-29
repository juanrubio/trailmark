# Run via ./tapes/record-showcase.sh: it builds the real application and
# supplies an isolated launcher with fictional session logs and memories.
Output ../docs/media/showcase.gif
Set Shell bash
Set Width 1440
Set Height 900
Set FontSize 18
Set FontFamily "DejaVu Sans Mono"
Set Padding 16
Set Framerate 12
Set CursorBlink false
Set Theme { "background": "#191e20", "foreground": "#e5e9e4", "cursor": "#ade6c2" }

# Start on a populated overview, without shell setup or indexing flicker.
Hide
Type `"$TRAILMARK_DEMO_BIN"`
Enter
Wait+Screen /Make search feel instant/
Sleep 1s
Show
Sleep 3s

# Recognize recent work across projects and harnesses.
Type "j"
Sleep 1500ms
Type "j"
Sleep 2s

# Read one overview in full screen, with its Markdown formatted.
Enter
Sleep 700ms
Enter
Sleep 3s
Escape
Sleep 500ms
Escape
Sleep 700ms

# Search every session, then open a result at its match.
Type "s"
Sleep 700ms
Type@90ms "timeout"
Sleep 300ms
Enter
Wait+Screen /3 matches|1 match/
Sleep 2500ms
Down 2
Sleep 1s
Enter
Sleep 3s
Escape
Sleep 400ms
Escape
Sleep 700ms

# Find a project by typing part of its name.
Type "p"
Sleep 1s
Type@120ms "harb"
Sleep 1s
Enter
Sleep 1500ms

# See where a session would open; never open or copy it.
Type "r"
Wait+Screen /new window/
Sleep 3500ms
Escape
Sleep 700ms

# See what a review of the past sessions would read; never start it.
Type "b"
Wait+Screen /New: \d+ sessions?/
Sleep 4500ms
Escape
Sleep 700ms

# See what runs in tmux: a private server with fictional windows.
Type "x"
Wait+Screen /3 sessions/
Sleep 1s
Type "j"
Wait+Screen /Conversation/
Sleep 3s
Escape
Sleep 700ms

# Browse what the agents saved to memory, across all projects.
Type "p"
Sleep 500ms
Up 6
Sleep 500ms
Enter
Sleep 700ms
Type "m"
Sleep 2s
Type "j"
Sleep 500ms
Type "j"
Sleep 500ms
Type "j"
Sleep 3s
Type "m"
Sleep 2500ms
Hide
Type "qy"
Sleep 500ms
