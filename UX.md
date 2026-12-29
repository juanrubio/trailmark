# Trailmark — TUI experience

- **Status:** Normative interaction design; MVP and visual refinement implemented, terminal acceptance tracked in [validation](docs/validation.md#visual-refinement-validation-2026-10-16)
- **Date:** 2026-10-14
- **Visual requirements updated:** 2026-10-16
- **Related:** [PRD](PRD.md), [MRD](MRD.md)
- **Interactive concept:** [Open the terminal-style mockup](docs/mockups/index.html)

The standalone HTML concept uses fictional data and requires no server or external assets. It includes recent work, older-session scope, continuation decisions, and transcript search. Click controls or use the documented keyboard hints; the outer controls switch light/dark and wide/narrow presentations. Provider capability examples are illustrative; it reads no real logs and prepares or executes no native commands.

### Concept screen gallery

| Screen | Preview |
| --- | --- |
| Recent work and selected-session overview | [Wide layout](docs/mockups/01-recent-work.png) |
| Time-window selector | [Today through All time](docs/mockups/02-time-window.png) |
| Older sessions | [All time with a session from 38 days ago](docs/mockups/03-older-sessions.png) |
| Resume / fork / clean-session choice | [Continuation sheet](docs/mockups/04-continuation.png) |
| Transcript with highlighted matches | [Transcript search](docs/mockups/05-transcript-search.png) |
| Narrow layout | [Recent list](docs/mockups/06-narrow-list.png), [session overview](docs/mockups/07-narrow-overview.png) |
| Light theme | [Recent-work overview](docs/mockups/08-light-theme.png) |
| Harness filtering | [Harness selector](docs/mockups/09-harness-filter.png), [Codex sessions only](docs/mockups/10-codex-sessions.png) |

The concept demonstrates browser interactions and visual hierarchy; it does not validate native terminal rendering or the 80×24 implementation. Source settings, indexing, and real provider commands are outside this visual prototype. Its outer scene controls are presentation controls, not proposed TUI navigation tabs.

## 1. Experience goal

Open Trailmark and remember what you have been working on over the last few days. Recognize the purpose and directory of a session, glance at where you left off, and choose whether to resume, fork, or start a clean conversation in that area.

The home screen must be useful before the user types anything. Transcript viewing and content search are secondary MVP tools for answering questions that the overview cannot resolve.

The first release is a TUI with a minimal launch interface: `trailmark`, `--help`, and `--version`. Navigation, filters, search, refresh, source status, and cache controls belong inside the TUI.

## 2. Information hierarchy

Every session card answers these questions in this order:

1. **What was this for?** A prominent purpose label from the native title or a clearly labeled request excerpt.
2. **Where was I working?** Project name and enough cwd/worktree path to distinguish it from other sessions.
3. **When, and with which agent?** Relative last activity and a textual provider label.

The selected overview adds the full path, initial request, latest substantive exchange, and continuation choices. IDs, raw log locations, parser details, and indexing diagnostics belong in a details/status view. They must not displace purpose or directory in ordinary browsing.

Avoid a dashboard of counts, charts, usage statistics, or large decorative headers. Use the terminal space for recognizable work and its context.

## 3. Home: recent sessions

Default scope is the current project — when Trailmark launches inside a project with recorded sessions — over today plus the previous six local calendar days; outside such a project, default scope is all projects. Inside a Git repository, **Current project** covers its main root, its linked worktrees, and every directory inside them; elsewhere it covers the launch directory and the directories inside it. Sessions recorded in parent directories are not part of it. Group by last-active day, then newest first. Use Today, Yesterday, and weekday/date headings. Include the year in headings, card ages, and the overview for dates outside the current year. Within the last week a card shows weekday and time; older cards show the date, such as `23 Nov`. Show each session once. A session started a month ago and used today belongs under Today. A time more than five minutes ahead of the clock, as from a machine with a wrong one, shows as its date and time, under that calendar date's own heading above Today, and stays visible in every time window; a smaller difference reads **just now**.

Offer Today, 3 days, 7 days, 30 days, and All time in the time selector (`w`). These are view filters, not retention limits: sessions older than seven days remain indexed and accessible. The list footer offers **Show all time** as a direct route to older work. Each launch prefers 7 days in the launch directory's project when it has recorded sessions (a Git repository or a known session directory), and all projects otherwise. The first index of an empty cache applies the same project default when its sessions arrive; a project the user has already chosen is kept. If no sessions exist in the active project/harness scope, try 30 days, then All time, stopping at the first populated window. Repeat this automatic choice when selecting a project or harness and when applying scan results. An explicit choice in the time selector fixes that window for the rest of the run, even if empty. Metadata text filtering never triggers expansion. If the scope has no sessions at any age, retain the 7-day empty state; unknown dates can appear under All time. The header must always show the current scope. Dates with no sessions need no empty headings.

### Project selector

`p` lists **All projects** and **Current project**, then every project with indexed sessions, newest activity first. Each project row shows its name, its path (home shortened to `~`, elided in the middle) and a session count. The count covers all indexed sessions of that project, not only those in the current time window or harness.

Typing filters at once: every space-separated term must occur, ignoring case, in the name or path. Because `j` and `k` are text here, arrows move; Page Up/Down and Home/End jump, and the list scrolls with the selection. Backspace edits the query and Esc clears it before a second Esc closes. With a query, All projects and Current project appear only if their labels match. When nothing matches, the selector says **No projects match**. Rows never wrap, and two rows with the same name stay distinguishable at 80×24. Paste works as in other inputs.

#### Repositories and worktrees

A repository is identified by its Git common directory, read from the filesystem; the `git` binary is never run. Its row covers every directory and linked worktree with sessions, including those of a bare repository. When it has more than one, each distinct directory and worktree root is listed below it, indented, and covers only itself and the directories inside it; a row that would show the same sessions as the repository is omitted. A repository with one directory has one row. **Current project** uses the same grouping.

A submodule is its own project and independent clones stay separate. A directory that no longer exists keeps its own exact-path row, even if its parent still exists. The home directory and the filesystem root match only themselves, so a version-controlled home directory does not collect unrelated directories below it.

Directories are resolved in the background, at launch and after each scan. Until then, scopes use path containment. Results do not move the selection or replace a scope the user chose.

### Harness filtering

The header includes a **Harness** selector alongside time and project. Press `h` or select the control to choose **All harnesses**, **Codex**, **Claude Code**, or **Antigravity**. Show per-harness session counts within the selected time/project scope. Harness refers to the coding tool that created a session, rather than its model or a child-agent role.

The active selection remains visible in the header and combines with existing time, project, and text filters. Opening a session or returning from its transcript preserves the selection. Cross-session content search uses the same harness scope. **All harnesses** clears only this filter; a zero-result combination explains which filters are active and lets the user adjust them.

When the `/` filter matches nothing in the current scope but matches elsewhere, say how many sessions match outside it, name the filter text, project, harness, and time window, and offer **Tab**. Tab keeps the text and widens project, harness, and time together to All projects, All harnesses, and All time, showing exactly the promised count. It works while typing, where printable keys are text, and after Enter. When nothing matches anywhere, say so and offer no widening.

### Wide layout: 110 content columns or more

The list takes about 45% of the inner content width and the overview takes the rest. With the normal two-column side gutters, this layout starts at 114 terminal columns. Selecting another card updates the overview without opening a new screen. This wireframe uses fictional session content; it shows information placement rather than exact terminal dimensions.

```text
 Trailmark    Last 7 days · All projects · All harnesses                  Updated just now
 ━━ Sessions ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┬── Overview ─────────────────────────────────
 Today                                    │ Improve the recent-session UX
 ▌ Improve the recent-session UX          │ trailmark · Codex · Today 10:42
 ▌ trailmark  ~/repos/trailmark            │
 ▌ Codex · 20m ago                        │ Directory
                                          │ /home/dev/repos/trailmark
   Repair the deployment flow             │
   music-lab  ~/repos/music-lab            │ Purpose                         Native title
   Claude Code · 2h ago                    │ Improve the recent-session UX
                                          │
 Yesterday                                │ Initial request
   Investigate refresh failures           │ Make recent work easy to recognize by
   dashboard  ~/worktrees/dashboard-fix    │ session purpose and project directory.
   Codex · Yesterday 17:30                 │
                                          │ Latest exchange
 Mon 12 Oct                               │ Agent reported
   Review the migration plan              │ Updated the overview and navigation design.
   infra  ~/repos/infra                    │ Implementation has not started.
   Claude Code · Mon 09:15                 │ Continue with this work
                                          │ [r] Resume   [f] Fork   [n] Clean session
                                          │ Opens a sheet first. Nothing starts until
                                          │ you confirm there.
 ─────────────────────────────────────────────────────────────────────────────────────
 ↑↓/jk Select   Enter Overview   p Project   w When   / Filter   t Transcript   ? Help
```

Each card normally uses three lines: purpose; project/path; provider/activity. Cap the purpose at two lines when necessary, keeping card height predictable. Separate cards with one blank row and follow day labels with a muted horizontal rule. Do not draw a heavy box around every card. The selected card uses a full-width background and a left selection marker on every card row. Align provider left and activity right when space permits; preserve readable metadata in compact layouts.

Purpose text may be truncated with an ellipsis in the list; the overview exposes the full label. Shorten the home directory to `~` and elide middle path segments if necessary. Retain distinctive parent/worktree segments when basenames collide. The full cwd must always be accessible in the overview and copyable.

### Full screen

In the wide layout, **Enter** with the right pane active shows that pane alone, over the whole width: the page that narrow terminals show, with the same header, footer, and keys. It works in Sessions and in Memories. In Sessions the page is still the overview, with its actions at the bottom; `t` opens the whole conversation.

| Key | List active | Right pane active | Full screen |
| --- | --- | --- | --- |
| Enter | Makes the right pane active | Full screen | No action |
| Esc, `q` | Memories closes; in Sessions `q` asks to quit | Makes the list active | Two panes, with the right pane active |
| Tab | Makes the right pane active | Makes the list active | No action |

The footer names both ways: **Enter Full screen** in the right pane, **Esc Two panes** in full screen. A key that does nothing on a page is not in its footer.

- What opens over the page (transcript, sheets, selectors, Settings, Memories, tmux sessions, help) returns to it. If its session or memory is no longer listed by then, or disappears while it is shown, there are two panes again, with the list active.
- The page stays in full screen at every width. In a terminal too narrow for two panes, Esc returns to the list. A page opened with Enter in a narrow terminal is not in full screen: widening the terminal shows two panes.
- An overview opened from search results returns to them with Esc, as it does without full screen.
- When the width changes, by full screen or by resizing, the text at the top of the pane stays there, as far as the end of the text allows. Going back shows the same rows as before. A match of the find, or of a search in a memory, that was in view stays in view.

### Narrow layout: 80–109 columns

Show a full-width recent-session list. Enter opens the same session overview as a full-width view; Esc returns to the original selection and scroll position. The list still shows purpose, directory, provider, and recency. Transcript reading remains a separate `t` action.

```text
 Trailmark     Last 7 days · All projects · All harnesses
 ────────────────────────────────────────────────────────────────────
 Today
 ▌ Improve the recent-session UX
 ▌ trailmark  ~/repos/trailmark
 ▌ Codex · 20m ago

   Repair the deployment flow
   music-lab  ~/repos/music-lab
   Claude Code · 2h ago

 Yesterday
   Investigate refresh failures
   dashboard  ~/worktrees/dashboard-fix
   Codex · Yesterday 17:30
 ────────────────────────────────────────────────────────────────────
 ↑↓/jk Select   Enter Overview   p Project   w When   / Filter
 t Transcript   ? Help   q Quit
```

Support 80×24 without clipped actions or overlapping panels. Below that size, show a concise size notice if the core interface cannot fit. Under 40×12, where only that notice is drawn, `q` quits at once, Ctrl+C still works, and other keys and pastes are ignored. Resizing across layouts must preserve the selected session, filters, and reading position.

## 4. Purpose and latest context

Use a native title where available. Otherwise extract a concise portion of the first substantive user request and label its origin **Request excerpt**. Ignore recognized setup/injected instructions. If neither is usable, display **Purpose unavailable** and allow transcript inspection.

The overview labels the origin and shows initial request and latest exchange separately. A session that changed direction may have an old title; displaying its latest context helps the user notice that. Do not present an extractive preview as a verified account of the whole session.

In the latest exchange, **User** and **Agent reported** stand on a line of their own above the text, so that a reply can start with a heading or a table. Label completion claims **Agent reported** and tool evidence **Recorded tool result**. Neither warrants a generic green “Done” badge or a recommendation that a session is safe to resume. Display recency as last recorded activity, not a claim that an agent process is currently running.

Purpose quality is central to acceptance: a list full of IDs, setup text, or indistinguishable “continue” labels fails the recognition goal even if the parser is correct. Use the PRD recognition tasks to evaluate this before adding more providers or generated summaries.

### Recorded session details

After the initial request and latest exchange, the scrollable Overview shows recorded models and reasoning efforts, Git context, token usage, and latest-turn outcome/timing. Keep the purpose/path and conversation excerpts first and continuation actions pinned. Multiple observed models or efforts remain visible; Git labels describe the log's recorded state rather than the current checkout.

Input token totals include cache reads/writes. Cache values are subsets of input, and reasoning is a subset of output; do not add these breakdowns to totals a second time. Display missing values as **Unavailable**, distinguish them from recorded zero, and qualify usage that may include inherited history. Duration is a recorded measurement, not elapsed time since the session began. A completed turn does not establish task success or current process status.

The **Recorded work** section starts collapsed. With Overview focused, `e` expands/collapses recorded file changes and command results. Show bounds and missing coverage explicitly. Expansion does not select a different session or expand its child sessions, and changing sessions resets it. Overview find includes metadata and currently expanded work; toggling the section recomputes matches and clamps the scroll position. Existing gutters, themes, page navigation, and no-color behavior apply to these details.

### Find within the overview

With the overview focused (Enter from the list), `/` opens a local
find input. Search the current session's displayed details, including
purpose, directory, initial request, and latest exchange. This is a
literal, case-insensitive text search; it does not search the complete
transcript or change the session-list filter.

Enter applies the query, highlights matches, and reveals a matching
passage. Show the match count or an explicit no-match state; `[` and
`]` move between matches and scroll the detail while the continuation
actions stay in place. Distinguish the active match with an additional
focus cue. An empty query clears the search; Esc while editing cancels
the draft and restores the previous applied query. Printable action
keys belong to the input while editing. Changing sessions resets the
overview search, and resizing keeps matches aligned with rewrapped text.

## 5. Continuation choices

Expose the three choices in the selected overview. Their semantics are stable across providers; availability depends on the adapter's validated native capabilities.

| Choice | Meaning | Required context |
| --- | --- | --- |
| Resume | Continue the same native conversation with its existing history. | Native session identity, source provider/store, and original cwd. |
| Fork | Create a separate native conversation from the selected history where supported. | Validated native fork support, session identity, and target cwd. |
| Clean session | Start with no inherited conversation in the selected directory. Normal project instructions/configuration still apply. | Selected provider and original cwd; no transcript is attached automatically. |

Choosing an action opens one compact sheet, not a confirmation followed by another modal. The sheet shows, in this order:

- The selected action, session purpose and provider.
- The complete validated native command, including cwd, provider-store context and the user's own options.
- A plain-language description of its history behavior, and the exact target directory.
- What **Enter** does, always visible: `Open in tmux session "harbor" (new window)`, `… (new session)`, or `Open in this terminal`. If the end of the command is not visible, a line above says so.
- **o** Open in this terminal, **c** Copy command, and **Esc** Back.

```
 Enter Open in tmux session "harbor" (new window)
 o Open in this terminal  c Copy command  Esc Back
```

Enter never copies, and nothing starts before a key on this sheet. Trailmark finds out in the background where the command would open, and shows **Checking where…** meanwhile. Enter or `o` pressed during that time opens once, when the check has ended. If the destination has changed when it is about to open, the sheet shows the new one and waits for another Enter. Errors stay on the sheet, and copying stays available.

- With tmux, it opens in a new window of the session named after the project's folder, or creates that session. If another project has a session of that name, the next free name is used (`harbor-2`). The window is named after the harness, such as `claude`.
- Without tmux, only **Open in this terminal** is offered, and tmux is not mentioned. A tmux that is too old is.
- When Trailmark cannot open a command at all, for example because the harness is not on the PATH, the sheet gives the reason and offers only copying.

If the conversation is already open, the sheet says where, in place of opening it:

```
 This conversation is already open in tmux session "harbor", window 1.
 Enter Go to it
 f Fork it instead  a Open anyway  c Copy command  Esc Back
```

Going to it is offered only when it is in tmux, and forking only when the harness supports it. **Open anyway** returns to the normal sheet, keeps the warning, and covers that one launch. Where the harness is running in the same folder and nothing says which conversation it has, the sheet only adds a note.

When the agent ends, or the user detaches, Trailmark is back in the same place: selection, filters, time window and scroll are unchanged. It scans again and applies the result at once, unless something has been opened over the list; then it waits as **New activity**. If an agent fails, its message stays until Enter.

If no clipboard helper succeeds when copying, send the text to the terminal clipboard (OSC 52) and keep it on screen as selectable text. The message says it was sent and may need terminal support; it never says it was copied. Text over 74,994 bytes is not sent, and the message says why.

For unsupported forks, keep the choice visible but label it unavailable with the reason. Do not pretend a fresh session with pasted text is a native fork. For a missing directory, show the recorded path and disable opening and copying; never silently use Trailmark's launch directory. The UI must not create directories or rewrite native sessions.

Selected-context copying is available as a separate supporting action. It includes provider, session identity, and passage provenance and shows what will be copied. Copied context and memory text has terminal control and escape sequences removed, keeping newlines and tabs, so the preview and the clipboard agree. A directory path is copied exactly; one containing control or bidirectional characters is not copied, and the menu says why. A clean-session action does not insert that content automatically.

### Reviewing past sessions

`b` in the list or the overview opens a sheet for the project of the selected session. Its command starts a **new** conversation in which the user's own agent reads what past sessions of that project hold, of all harnesses, and lists findings. The [design](docs/session-review-design.md) has the reasons.

```
 Review past sessions

 Project: lantern
 Last review: 2 Dec 2026, 5 findings
 New: 4 sessions, about 35,000 tokens (Claude Code 3 · Codex 1)

 Agent: Codex   Tab Antigravity · Claude Code

 Command
 cd -- /home/user/work/lantern && codex 'Do the Trailmark review in …'

 What happens
 Your agent reads the new sessions of all harnesses with their outputs, and
 5 earlier findings. It checks what it finds against this project, and shows
 at most 12 findings. What it reads goes to the provider of Codex.
```

- The logs are read again first. Meanwhile the sheet shows **Reading the logs…** and only Esc works; an earlier press of another key is not kept. The result is also applied to the list, as after any scan. Closing the sheet ends the counting, not the scan.
- The sheet says how much will be read, how much is left for the next review, what may be missing and why, which sessions are not included because their folder no longer exists, and which earlier reviews are not finished. None of these stops a review.
- **Tab** and **Shift-Tab** change the agent, but not while a command is being copied or opened. Only harnesses on the PATH are offered: first the one of the last review of the project, otherwise the one of the selected session. The user's `agent_options` are not used, and the sheet says so if there are any.
- **Enter**, `o`, `c` and Esc do what they do on the other sheets. The folder that the agent reads is written on Enter, `o` or `c`, and not before. If the sessions have changed since they were counted, they are counted again, and the sheet waits for another press.
- With nothing new, the sheet says so and offers `a`, which reads everything again.
- When no review can be offered, the sheet gives the reason: no harness, no usable project folder, the cache being cleared, or a place for the reviews that is inside the project.

When the agent ends, Trailmark scans, and then saves the review if the agent finished it: **The review of lantern is saved, with 5 findings. Press b to see where.** Otherwise it says that the review is not finished, and that its conversation can be resumed. It says nothing about a review whose agent still runs when another one ends. Finished reviews are also saved whenever the sheet opens for the project, as a review can be started from a copied command, or its agent can stay open. The end of the sheet names the file with the last findings.

## 6. Navigation and keyboard contract

Show only relevant keys in each view, with full help available through `?`. Key hints wrap onto as many lines as the width needs, breaking only between hints; from 80 columns every hint of a view is visible. In smaller terminals the footer limit drops middle lines and keeps the last, and `?` lists every key. Text inputs own printable keys while focused, so typing `q`, `r`, or `n` cannot quit or trigger actions. Pasting inserts into the focused input as a single line: leading and trailing line breaks are dropped, other line breaks and tabs become spaces and control characters are removed. A paste with no focused input is ignored.

| Key | Recent list / overview | Transcript / content-search results |
| --- | --- | --- |
| Arrows or `j`/`k` | Move selection; scroll when overview has focus. In the project selector only arrows move. | Select a transcript message or search result. |
| `J` / `K` | No action in the session list. | Scroll transcript text down/up by one rendered line. |
| Page Down / Page Up | Page the focused overview. | Page transcript text down/up across the full session. |
| Enter | Focus/open selected overview. Wide layout, overview focused: full screen. | Open the selected search result at its matching passage. |
| Tab / Shift-Tab | Wide layout: switch the active pane between list and overview; the header rule shows which one it is. Narrow layout and full screen: no action, as only one pane is visible. Tab first widens the scope when the list filter offers it. | Move between available controls. |
| Esc | Close input/sheet, then return from full screen to two panes, and from overview to list. | Return to the originating overview/results with state preserved. |
| `p` | Project selector, including All projects and Current project; type to filter. | Available through help/menu if needed. |
| `w` | Time-window selector. | Scope selector in cross-session results. |
| `h` | Harness selector: All harnesses, Codex, Claude Code, Antigravity. | Harness scope in cross-session results. |
| `/` | List: filter visible purpose/project/path/provider labels. Focused overview: find within its details. | Search within the open transcript. |
| `s` | Enter explicit cross-session content search. | Edit the cross-session content query in results. |
| `t` | Open the selected session's transcript. | Return path is Esc. |
| `m` | Open Memories (read-only provider memory stores). | In Memories: back to sessions. |
| `x` | tmux sessions: what runs in each window, and attach. | Not available; return to the overview. |
| `r` / `f` / `n` | Open the sheet for resume / fork / clean session. | No continuation shortcuts while reading; return to overview. |
| `b` | Open the sheet that reviews the past sessions of the project. | Not available; return to the overview. |
| `]` / `[` | Focused overview: next / previous local match. | Next / previous match. |
| `c` | Copy menu: directory or available context. | Copy selected message/exchange with provenance. |
| `v` | Focused overview, or the list with the overview beside it: switch between formatted text and its source. | Transcript: the same switch. In Memories: a switch of its own. |
| `e` | List: expand/collapse explicit child sessions. Focused overview: expand/collapse recorded work. | Transcript: expand/collapse tool activity. |
| `R` | Apply new activity that is waiting; otherwise rescan and apply the result, keeping selection and filters. **Refreshing sessions…** shows while it runs and further presses start nothing. A result that arrives during reading, search, or a dialog waits as **New activity**. | Refresh available from home after returning. |
| `,` | Sources/settings: theme, roots, exclusions, scan status, database size, cache controls. | Return to home for settings. |
| `?` | Contextual help. | Contextual help. |
| `q` | Ask to quit from home; close a nested overview first. | Return from the reading/search view. |

From a focused overview, `p`, `w`, `h`, `m` and `,` do what they do in the list. Closing the selector, Settings or Memories returns to the overview of the same session, at the same place; if that session is no longer listed, focus is on the list. In an overview opened over search results those five keys do nothing, so that the results underneath stay in step.

These are initial bindings to validate in a working TUI. Keep the overview and transcript bindings documented consistently; do not repurpose `n` for next match when it means clean session elsewhere.

When `q` would exit the application, show a centered **Quit Trailmark?**
modal with **Cancel** selected by default. Arrows or Tab select Cancel
or Quit; Enter activates that choice, `y` confirms quitting, and `n`
or Esc cancels. Repeated `q` must not bypass confirmation. Cancelling
preserves selection, filters, and reading position. Nested views retain
their back/close behavior; Ctrl+C remains an immediate exit.

Give the quit modal a raised surface, a theme-accent border and bold title,
and a short explanatory line. Use padded, clearly separated Cancel and Quit
buttons: the selected Cancel uses an accent fill and the selected Quit uses
the warning color, both with contrasting text. Retain a visible selection
marker in no-color mode. Separate the keyboard hints from the actions with
a rule, and keep the title, both buttons and complete hints readable down
to 40×12. This styling is specific to the quit confirmation.

## 7. Secondary transcript reading and search

Transcript reading is one explicit action away from a session. Arrows and `j`/`k` select messages; `J`/`K` scroll the text one rendered line at a time, while Page Down/Up scroll by a viewport. Show readable roles, timestamps where present, formatted text (below), and collapsed tool activity. Tool calls and their output are shown as recorded. Wrap prose at word boundaries within the inner frame, preserving source line breaks and indentation; split overlong tokens when necessary. Copy actions keep the text's own lines and indentation, without terminal control or escape sequences (section 5). Preserve session purpose and directory in the view header. Allow opening an overview excerpt at its source message.

`/` in the transcript searches that session, shows a match count, and highlights results. `[` and `]` move through matches: through each highlighted match in a message, then on to the next matching message, scrolling so that the match itself is on screen. The status counts matching messages and, when one holds several matches, the position within it ("Match 2 of 7 · 3 of 5 in this message"). Highlighting arrives shortly after the text; the view then scrolls to the match, and keeps it in view through a resize, unless the user has scrolled or moved since. Without highlighting, `[` and `]` move between matching messages. Reveal a matching tool output even when tools are normally collapsed.

In both transcript and cross-session search, an unquoted term also matches longer words that start with it (`deploy` finds *deployment*) when its last word has two or more characters. Punctuation next to letters or digits is not searched and does not count, so `C++`, `C#` and `-a` match the word `c` or `a` exactly, as one-character terms and double-quoted phrases do, and a path keeps its parts together with only the last one open-ended. Terms the index has no words for are looked up in the text itself, as displayed, and match anywhere in it, exactly as typed except for the case of A–Z: a term without letters or digits, such as `->`, `&&` or an emoji, and a term with Chinese, Japanese, Thai, Lao, Khmer or Burmese characters, as those scripts put no spaces between words. Every term must still occur in the message. When all terms are of this kind there is no relevance score: conversation matches come before tool output, then the most recent session first. Results, the passage opened from a result, and transcript search highlight what matched.

Cross-session content search is an explicit `s` mode. Its header says **Search session content** and displays project, time, and harness scope. Results show matching snippets and open at the matching passage. A snippet too long for the width drops its beginning so that the match stays visible, and the key hints wrap rather than being cut off. A match in a session's purpose or directory opens that session's overview over the results, whatever scope it was found in; Esc returns to them, and if a scan removes that session, they return with the reason. Leaving the results restores the earlier overview's scroll position, expanded work and find. In the results, `w` and `h` open the usual selectors and search again if the scope changed, `s` edits the query as `/` does, `?` lists these keys, and `c` previews the selected passage with its source before copying; a metadata match has no passage, and the view says so. Preserve the recent list's selection and filters when returning. The current selected or automatically expanded time window applies; offer All time when no match is found. The search runs in the background: results show **Searching…** until it finishes, and the interface stays usable. Results list the 50 best-matching sessions; when more matched, the view says **Showing M of N sessions**, counting the listed sessions, those matched only by purpose or directory included, and a session left out is not brought back by a match in its purpose or directory. Esc cancels it and returns home; editing the query or broadening the scope replaces it, and results from a replaced search are never shown.

Clamp scrolling to the actual beginning and end of the visible content
in the transcript, the overview, the continuation sheet and the copy preview. Repeated scrolling beyond an edge
must not accumulate hidden movement: the first key in the opposite
direction moves immediately when more content exists. Resizing and
expanding/collapsing content must retain valid scroll bounds. A search
or next/previous-match jump must reveal its target without retaining an
unrelated text-scroll offset. Both line scrolling and Page Up/Down load adjacent transcript pages in either direction, including previously evicted messages, so the loading boundary never becomes a scrolling endpoint.

The home-screen `/` filter remains a lightweight way to narrow recognizable cards. Esc restores the previous text and selects the same session as before, even if a scan moved it; only a session that is gone falls back to its old position. It must not unexpectedly replace the day-grouped overview with relevance-ranked transcript results.

### Formatted text

Agents write Markdown. The overview, the transcript and Memories show it formatted, and `v` switches to the source and back. The overview and the transcript share one switch and Memories has its own; both start formatted. After switching, the text at the top of the pane is still on screen.

- **Agent replies and memories** are shown without the marks of headings, emphasis, code, lists, quotes, links and tables. Nothing else may be missing: tags, link definitions and anything that is not recognized are shown as written. Links show their address after the text.
- **What the user typed** (their messages, the initial request) keeps every mark and only gains styles and alignment. Typed text is often not Markdown: without its marks, `__init__.py` would read `init.py`.
- **Without color,** and in ASCII mode, all marks are kept, because styles alone cannot carry the difference.
- Prose wraps at 100 columns, or at the width if that is less. Code blocks and tables may use the full width. A table whose columns would get too narrow is shown as written. Long code lines continue on the next row.
- A single line break is kept in session messages, where people type them with meaning. In Memories the lines of one paragraph are joined.
- Code blocks that name a language have syntax colors from the theme: keywords in the accent, strings in the path color, comments muted. The warning color is not used.
- In the transcript, the visible characters of a match are highlighted and hidden marks in it are skipped. A message whose match contains a letter or digit that the formatted text does not show, or nothing visible at all (a search for `**`), is shown as its source until the search ends. Overview find looks for the text as displayed; in the source view it finds the marks too. A highlight always covers whole characters, accents and joined emoji included.
- The items of a numbered list keep the numbers they were given. Only a list that repeats one number (`1.` `1.` `1.`) is counted.
- A text over 256 KiB, or one that would take too long to format, is shown as its source. The line under its heading says so and why, short enough for the narrowest layout.
- Copying always copies the source.

### tmux sessions

`x` lists every session on the tmux server Trailmark would use, with its windows, whoever opened them. A window is labelled by the agent that runs in it, or else by its command; `+1` says that another pane runs something else, and `(ended)` marks a pane whose program has ended. The details give its folder, the conversation if Trailmark knows it and has it in the index, when it was last active, and whether a terminal is attached. Below the wide layout they are under the list, or, in a small terminal, only the conversation, beside the label.

Enter attaches to the selected window, or switches to it when Trailmark itself runs in tmux. Detaching returns to this screen. `/` filters by session, label, folder and conversation; the first Esc clears the filter and the next one goes back. The list is read when the screen opens, on `R`, and on return, never by polling. If the selected window has closed, the nearest one is selected and the screen says so. Without tmux or without sessions, it says that.

### Memories

`m` from the session list opens the read-only Memories view of Claude Code and Codex memory stores; `m` or Esc returns to the session list with its selection, filters, and scroll intact. The two modes are visually distinct: the Sessions top bar shows the accent-colored **Trailmark** wordmark, while Memories shows an inverted accent **Memories** badge; over a single pane its header rule is accent-colored too. Both status bars advertise `m` for switching modes. The current harness and project carry into Memories, where Current project, a repository, and a single directory mean what they do in Sessions (see Repositories and worktrees), including for directories recorded only by memories; until a directory has been resolved, containment decides. Unlike the harness and project, the session list's seven-day window does not carry over. A later visit adopts the session scope again only if it changed since the last one, starting at the top of the list and keeping the Memories filter and search text; otherwise the scope chosen inside Memories stays. Wide terminals show an entry list beside the selected memory (Tab changes the active pane, and Enter shows the memory in [full screen](#full-screen)); narrow terminals open the detail with Enter and return with Esc.

`/` and `s` always work on the list. Pressed while a memory is being read, they make the list active first, at every width and in full screen: `Esc` returns to that memory, at the same place and in full screen if it was, and `Enter` keeps the list active. `p`, `h`, and `a` leave the memory open if it is still listed; otherwise the list becomes active.

Default browsing shows notes and consolidated sections; `a` cycles the category sets (All → Indexes and overviews → Supporting and raw → default). `p` and `h` open the same selectors as in Sessions, with the current choice preselected; Enter applies and Esc changes nothing. The project selector filters as you type. It lists All projects, Current project when it is available, the projects with recorded memories grouped by repository as in Sessions, and Unknown/global for entries whose project has no reliable evidence. A project carried from Sessions stays listed when it has no memories. Each row counts the memories recorded there, whatever the other filters. `p` does nothing until the first load has finished, so the project carried from Sessions is kept. The harness selector lists All harnesses, Claude Code, and Codex, counting the memories in the current project and categories. The evidence (session association, rollout header, the recorded Claude directory name when it decodes to exactly one existing directory, global, unknown) is shown rather than a guessed project. `/` filters the list (Esc cancels), while `s` searches memory text with per-entry match counts and snippets centred on the match; `n`/`N` move in the raw view between the wrapped rows on which a match starts, so every match on a long line can be reached, and the status counts those rows. Scroll and match position start over whenever the selected entry or its content changes, and survive a refresh that leaves it unchanged. A note is formatted as described above, in the same frame in which it is selected; `v` toggles the exact raw source with line numbers. `R` is the only refresh and retains selection by entry identity. `c` copies the entry text with its `Source: path:line` reference; `o` opens a resolved note link or an unambiguous indexed-session reference — with several openable references it shows a chooser first — explaining ambiguous or missing references instead of guessing. `i` lists every memory source with its state (ok, missing, unreadable, empty, excluded), the directory symlinks it did not follow (with the resolved target, and how to add it only where that would read it), and any truncated, unreadable, or outside-root documents; empty states name the route to add a memory root. Source text is sanitized of terminal escapes, control characters, and bidirectional overrides before display; an unfinished or multi-line sequence never hides text beyond its own line, so raw line numbers match the source file. No action in this view writes to provider files.

## 8. Visual and state rules

The 2026-10-16 visual review found that the initial renderer retained the information hierarchy but omitted much of the mockup styling: the selection colored only one marker, paths inherited the terminal foreground, cards lacked spacing and day rules, the pane divider occupied one row, and the footer followed short content. The requirements below define the approved refinement. They are acceptance targets, not a claim that every terminal has been visually verified.

### Palette

Use a shared semantic palette across all views. **Green** retains the
original [mockup palette](docs/mockups/index.html) and remains the default;
**Blue** and **Amber** offer cool and warm alternatives. **Monokai** adds
vivid accents on pure black or white. Choose a theme in
settings (`,`, Theme, Enter). Enter applies and saves it, while Esc cancels.
The choice survives restart and changes no session filters or scan state.
A save failure keeps the prior theme and reports the problem. Each theme
adapts to light/dark terminal backgrounds; no-color mode overrides color
rendering while retaining the saved preference.

The table below defines Green's true-color targets. The alternatives keep
the same roles and hierarchy; shortcut/focus accents, selection fills,
paths, rules, panel surfaces, and text all come from the chosen palette.
Warnings and search highlights retain distinct semantic treatment.
Reduced-color terminals may use their closest supported equivalents.

| Role | Dark | Light | Use |
| --- | --- | --- | --- |
| Panel | `#191e20` | `#fafbf7` | Application content surface, including blank cells |
| Raised surface | `#202729` | `#eef1e9` | Headers and secondary surface emphasis |
| Main text | `#e5e9e4` | `#24342d` | Purpose and body text |
| Secondary text | `#a2aeae` | `#59685e` | Provider, dates, section labels, hints |
| Accent | `#ade6c2` | `#246941` | Selection edge, focus, keys, primary action, transcript roles |
| Selection fill | `#253c32` | `#dfeddf` | Entire selected card/option and primary action |
| Path | `#b2d3dc` | `#315e70` | Project directories and worktree paths |
| Separator | `#364144` | `#c1c9bf` | Pane, day, message, header/footer, and action-area rules |
| Gold | `#ddc38c` | `#795b20` | Search-match treatment and qualified status labels |

Use contrasting foreground/background pairs for highlighted matches, not gold text alone. The implementation uses dark ink (`#24342d`) on a gold fill (`#ddc38c` in dark mode, `#f2dcaa` in light mode); the light status-label foreground remains `#795b20`. Without color a match is bold and in reverse video, because bold alone is also what headings look like. Keep the active match distinguishable by an additional focus cue. Any gold status label retains explicit wording such as **Agent reported**; the color does not establish success or verification.

### Alternative palettes

| Theme / variant | Panel | Accent | Selection fill | Path | Warning |
| --- | --- | --- | --- | --- | --- |
| Blue / dark | `#171e29` | `#91c7ff` | `#243c58` | `#a8dcd7` | `#ddc38c` |
| Blue / light | `#f6f9fe` | `#215fa0` | `#dfebfa` | `#246663` | `#795b20` |
| Amber / dark | `#242019` | `#edc17a` | `#473720` | `#b8d2c2` | `#f0a28b` |
| Amber / light | `#fdf9f1` | `#845000` | `#f4e4c8` | `#3d6b53` | `#963b2d` |
| Monokai / dark | `#000000` | `#a6e22e` | `#272822` | `#66d9ef` | `#fd971f` |
| Monokai / light | `#ffffff` | `#486b00` | `#eef5db` | `#006b80` | `#965000` |

Amber uses peach/terracotta warning colors to distinguish warnings from
its gold accent. Theme-specific body text, secondary text, raised surfaces,
and rules complete each palette in `internal/tui/theme.go`.

Monokai is inspired by its namesake rather than a literal editor-theme port.
Its main surface and outer gutters are `#000000` in dark mode and `#ffffff`
in light mode. Selection fills and raised headers remain distinct so item
boundaries are visible. Lime/olive accents, cyan/teal paths, orange warnings,
and yellow search highlights preserve the established semantic roles. Light
mode uses darker accent colors for readable contrast on white. The existing
terminal background report chooses the variant; dark remains the fallback
when no report arrives. No-color mode leaves background painting disabled.

### Structure and component treatment

- **Screen frame:** fill the terminal background, reserving two blank columns on each side and one blank row above and below the application content. Use one side column at widths of 40–43 and omit the top/bottom row below 14 rows to retain the 40×12 minimum. Apply the same inner viewport to headers, footers, panes, transcripts, selectors, and sheets; header/footer rules span that inner width. The footer stays at the bottom of the inner frame even for an empty or short list. Wrapping, page movement, and resize calculations must all use the inner viewport so ordinary text never touches the terminal edge.
- **Status bar:** use distinct semantic colors within the footer, following the supplied Codex status-bar reference: theme-accent bold shortcut keys and new-activity cues (green by default), muted action descriptions and separators, amber partial-coverage/source warnings, and blue informational/find text. Keep explicit wording for every state and retain clear key labels without color. Preserve the pinned full-width rule and readable narrow layouts.
- **Wide panes:** allocate approximately 45% to the list and the remainder to the overview, accounting for padding and the divider. Keep the divider continuous throughout the body. Short content must not move it sideways or shorten it.
- **Active pane:** with a list and what is selected beside it, the header rule carries a title for each pane: **Sessions** and **Overview**, or **Memories** and **Detail**. The side that takes the keys is heavy (`━`), bold, and in the accent color; the other is thin (`─`) and muted. In ASCII mode they are `=` and `-`, joined by `+`. This uses the row of the rule and must be readable without color. With one pane on screen, and on the tmux screen, where only the list takes keys, the rule carries no titles.
- **Cards and day groups:** use the three-line card treatment in section 3, a blank row between cards, and day rules. The selection fill reaches the card's right edge and the marker spans its full height. While the pane beside the list is active, the selected card is quieter: a thin muted marker (`│`, in ASCII mode `:`) and the raised surface instead of the selection fill. Keep child indentation and relationship labels readable.
- **Overview:** use a prominent purpose, muted section labels, and a blue directory with a left rule. Separate continuation actions with a top rule and reserve their area below the scrolling detail. Resume receives the primary accent/fill treatment; labels and keyboard hints continue to identify all three actions.
- **Selectors and sheets:** use a consistent bordered panel, internal padding, selected-option fill, and separated heading/help or action rows. Fit the panel to the terminal; compact layouts must retain scrolling and reachable actions. Visual formatting must not alter copied commands or context.
- **Transcript and search:** use theme-accent role labels, muted timestamps, distinct path colors, and muted horizontal separators between messages or result groups. Highlight matches with a contrasting background, retaining the match count and navigation cues.
- **Supporting screens:** copy previews, help, and sources/settings reuse the same text, path, focus, and separator roles rather than introducing another palette.
- **Terminal adaptation:** use boldness, color, spacing, and alignment in place of the mockup's differing font sizes. Do not reproduce browser shadows, scene tabs, or presentation controls. Borders and padding consume terminal cells and must be included in width/height and scrolling calculations.

### Accessibility and state

- Use a single accent for selection/focus and text labels for providers. Reserve warning color for actionable issues; color must never be the only status cue.
- Keep purpose text high contrast, project/path readable, and age/provider visually secondary. Avoid dimming paths until they are difficult to read.
- Support light/dark terminal themes and a no-color mode. Do not require a special icon font; provide ASCII border/marker fallbacks.
- Show focus explicitly: the active pane is named in the header rule. Use space and alignment before adding borders. Avoid animation or spinners that shift card positions.
- Full paths wrap in the overview; list paths truncate intelligently. Do not rely on horizontal scrolling for basic identification.
- Text taken from logs or paths, including echoed input, search snippets, and error messages, is stripped of terminal escapes, control characters, and bidirectional overrides before it is measured and drawn. Single-line fields turn tabs and newlines into spaces; multi-line text expands tabs. This changes only the display: filtering, search, file access, and copying use the stored values.
- Background scans update a small status indicator. If new data changes order or day groups, or would add or drop a card, show **New activity · R to refresh** and keep the selected row steady. Other changed details, such as a new title or partial state, appear at once, without moving the selection, scroll position or open view. Removed/excluded content and reclassified non-session files disappear immediately after a successful scan, including from selector counts, without requiring `R`. Preserve surviving selection and ordering; when the selected entry disappears, select the nearest remaining entry, refresh its overview, and explain the change.
- Explicit child sessions stay collapsed beneath their parent when both match the active filters, with a visible child count. If the parent is missing or outside the filters, show the matching child as a labeled entry under its own activity date. Expanding a parent shows individual child purposes, paths, and timestamps; do not present child activity as the parent's own last activity.
- Last activity comes from available session events. If only a fallback timestamp is available, label it inferred in details. Unknown dates remain reachable under All time.

## 9. Empty, partial, and error states

| Situation | What the TUI shows and offers |
| --- | --- |
| Empty index, no saved indexing scope | Ask which files to index: modified in the last 7 days, last 30 days (recommended), or All history. State that all history can take a long time; Enter saves and starts, Esc skips, and `q` opens quit confirmation. Do not start parsing before confirmation. After a skip, a rescan, `R` or an added root on the still empty index asks again first; the added root is saved either way. |
| Initial scan with no cached sessions | A dedicated screen with an animated activity indicator, running file counts, elapsed time, and the current source. Discovery has no known total, so show activity rather than a percentage. Esc stops the scan and opens sessions already saved; `q` opens the usual quit confirmation. Keep these controls responsive during indexing. |
| Initial scan stopped or failed | Leave the progress screen, explain the outcome, and show any committed sessions. With no sessions, retain access to source settings and Rescan now. The next launch checks sources again, reusing unchanged indexed files. |
| Launch with cached sessions | Open the session list immediately and refresh in the background, preserving selection and explicit application of new ordering. |
| No sessions in the automatic seven-day scope | Try 30 days, then All time; show the chosen scope in the header. If no sessions exist at any age, retain the empty state and source-status actions. |
| No sessions in an explicitly selected window | Keep the chosen window and show its empty state with scope/source-status actions. |
| No configured/detected sources | **No session sources found** with Add root and source settings. |
| No metadata filter matches | The filter and active scope; when other scopes match, their count and Tab to widen (section 3). The scope changes only on request. |
| No transcript-content matches | Active project/time/harness scope, edit query, and broaden scope actions. |
| Some logs cannot be parsed | Valid sessions remain visible; a compact partial-coverage notice opens source details. |
| Source temporarily unavailable | Cached cards labeled stale, last successful scan visible, unavailable source actions explained. |
| Purpose/cwd missing | Explicit unavailable labels; do not invent a goal or substitute a directory. |
| Clipboard unavailable | Selectable command/context text; a "sent to the terminal" message, or a clear failed-copy reason when the text cannot be sent. |

Settings expose roots, exclusions, and cache clearing within the TUI. The cache-clear action explains that it removes Trailmark's derived data, preserves source logs and configuration, and that scanning can rebuild it. Clearing runs in the background and returns the disk space, and Settings says it is clearing for as long as it does, also after being closed and reopened; a failure to compact is reported separately from a failure to clear. Keep maintenance controls out of the normal recent-work flow.

In Settings, a confirmation takes its own view and scrolls when it is longer than the screen. A path being typed has its own line, showing its end and the cursor. Status and error messages stay above the key hints, however long the list is.

Settings also expose **Indexing scope**. Its file-modification cutoff
defers older files not yet indexed; cached history is retained and kept
fresh. Changing scope saves the choice and rescans. Show limited coverage
in browsing and empty states, with Settings as the route to older history.
The list's **All time** filter covers indexed sessions only and does not
expand indexing scope. Keep deferred files distinct from failed or excluded
files in progress counts.

## 10. UX acceptance

The [PRD](PRD.md) defines measurable recognition and performance targets. The design must additionally demonstrate:

- Purpose and project/path are recognizable before opening a transcript.
- Selecting a session immediately updates the overview without a second action in the wide layout.
- Resume, fork, and clean session have understandable history semantics and an unambiguous target directory.
- A user can complete the main flow by keyboard with visible hints, without memorizing commands.
- At 80×24, all primary information and actions remain reachable without overlap or clipped controls.
- Dark/light and no-color renders meet the [PRD visual acceptance criteria](PRD.md#visual-acceptance): full-card selection, readable paths, clear card/day separation, continuous pane rules, and stable footer/action placement. Compare against the mockup gallery; record real-terminal inspection separately from automated checks.
- Leaving a transcript, search, filter selector, or continuation sheet returns to a stable, familiar overview.
- Supporting search and source-management features do not crowd out recent-session recognition.
