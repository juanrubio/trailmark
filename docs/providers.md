# Provider contracts (Phase 1)

Verified on 2026-10-15 against the local stores and CLI help output.
Anything not listed as validated is unavailable in Trailmark rather
than simulated.

## Claude Code

- **Log location:** `~/.claude/projects/<encoded-cwd>/<session-id>.jsonl`
  (and under `$CLAUDE_CONFIG_DIR/projects` when set)
- **Record shape:** JSONL records with `type` (`user`, `assistant`,
  `attachment`, `system`, `summary`, `ai-title`, `custom-title`), shared `sessionId`, `cwd`,
  `timestamp`, `uuid`, and `parentUuid` fields. Message content is a
  string or an array of `text`, `tool_use`, and `tool_result` blocks.
- **Native title:** in order of precedence, `customTitle` from a
  `custom-title` record (set by the user), `aiTitle` from an `ai-title`
  record, then `summary` from a `summary` record. Within a kind the
  latest non-empty value wins. Without any, the first substantive user
  request is used as a labeled request excerpt. `ai-title` records have
  been observed in logs; `custom-title` is known from the installed
  Claude Code but has not been observed in a log.
- **Relationships:** a log whose conversation starts with an
  `isSidechain` record is a sidechain session. Older versions of Claude
  Code wrote the runs of subagents into the log of their session; what
  such a run was asked to do is shown as text of the agent. No
  session-level fork or parent field was observed, so no relationship
  is inferred from message-level `parentUuid` values.
- **Subagents:** a log anywhere below a `subagents` directory
  (`<project>/<session-id>/subagents/agent-<id>.jsonl`, including
  nested forms such as `subagents/workflows/<run>/`) is a child run.
  Its records carry the parent's `sessionId`, so its own ID is the
  filename, its parent is that `sessionId` (else the `<session-id>`
  directory name), and parent and child share the project directory as
  their store. Resume and Fork are unavailable for it; open the parent
  session instead. A sidechain log outside a `subagents` directory has
  no inferred parent.
- **Continuation (validated from `claude --help`):**
  - Resume: `claude --resume {id}`
  - Fork: `claude --resume {id} --fork-session`
  - Clean session: `claude` (launched in the recorded cwd)
  - A session outside `~/.claude` is prefixed with
    `CLAUDE_CONFIG_DIR=<home>` only when you chose that home (the
    environment variable, or a configured root that is exactly
    `<home>/projects`), because the tool loads settings, hooks, and MCP
    servers from it (see
    [configuration.md](configuration.md#provider-homes-in-prepared-commands)).
  - A session in `~/.claude` while `CLAUDE_CONFIG_DIR` points elsewhere
    is prefixed with `env -u CLAUDE_CONFIG_DIR`, not set to the default:
    the two keep their state in different files.
- **Open elsewhere:** while it runs, Claude Code keeps
  `<home>/sessions/<pid>.json`. Trailmark reads `pid`, `sessionId` and
  `procStart`, and counts it only if that process runs and started at
  that time (Linux). This is not documented by the provider. The `.key`
  files beside it are never opened.

## Codex

- **Log location:** `~/.codex/sessions/YYYY/MM/DD/rollout-<timestamp>-<id>.jsonl`
  (and under `$CODEX_HOME/sessions` when set)
- **Record shape:** first record `session_meta` with `id`, `timestamp`,
  `cwd`, `originator`, `cli_version`, and optional `git`,
  `forked_from_id`, and `parent_thread_id`; later `response_item`
  records carry `message`, `function_call`, `custom_tool_call`, and
  their `function_call_output` / `custom_tool_call_output` payloads;
  `turn_context` carries a fallback `cwd`.
- **Tool outputs:** `output` is either a string or an array of content
  items. Text parts are joined and non-text items (such as images)
  ignored; an output with no text is kept as `[non-text output]`, and
  any other shape as `[unrecognized output]`, without marking the
  session partial.
- **Identity:** the first `session_meta` defines the session's ID, cwd,
  start time, parent, fork, and git context. Some child rollouts repeat
  the parent's `session_meta` afterwards; later records are ignored.
- **Native title:** `thread_name` from `session_index.jsonl` keyed by
  session `id`; otherwise a labeled request excerpt. The file is read
  from every Codex home that has a session root (the parent of a root
  named `sessions`) at the start of each scan, and logs whose title
  changed are reparsed, so a rename or removal shows without the log
  changing. A missing file is normal. If it cannot be read or parsed,
  the scan reports it and keeps the indexed titles.
- **Relationships:** `forked_from_id` and `parent_thread_id` from
  `session_meta` are preserved verbatim. Nothing is inferred from
  timing or text.
- **Store:** parent links match within one store. For Codex that is the
  sessions root holding the `YYYY/MM/DD` directories, so a child
  started on a later day still nests under its parent. A log outside
  that layout uses its own directory.
- **Continuation (validated from `codex resume --help` and
  `codex fork --help`):**
  - Resume: `codex resume {id}`
  - Fork: `codex fork {id}`
  - Clean session: `codex` (launched in the recorded cwd)
  - A session outside `~/.codex` is prefixed with `CODEX_HOME=<home>`
    only when you chose that home (the environment variable, or a
    configured root that is exactly `<home>/sessions`), because the
    tool loads settings, hooks, and MCP servers from it (see
    [configuration.md](configuration.md#provider-homes-in-prepared-commands)).
- **Open elsewhere:** nothing says which conversation a running Codex
  has. Trailmark only notes that a `codex` process, other than its
  `app-server`, runs in the same folder (Linux).

## Antigravity CLI (`agy`)

Verified on 2026-12-23 against the local store and `agy --help`.

- **Log location:**
  `~/.gemini/antigravity-cli/brain/<conversation-id>/.system_generated/logs/transcript_full.jsonl`
  (falls back to `transcript.jsonl` when `transcript_full.jsonl` is
  absent; sibling compact `transcript.jsonl` and chunked copies under
  `chunks/` are ignored as non-session duplicates so each conversation
  produces one card). A full transcript that appears later replaces the
  indexed compact one at the next scan, whatever the indexing scope.
- **Record shape:** JSONL step records with `step_index`, `source`,
  `type` (`USER_INPUT`, `PLANNER_RESPONSE`, `GENERIC`, `ERROR_MESSAGE`,
  `SYSTEM_MESSAGE`, `CHECKPOINT`), `status`, `created_at`, `content`,
  `error`, `model`, `input_tokens`, `cache_read_tokens`,
  `output_tokens`, and `tool_calls`. `USER_INPUT` content wrapped in
  `<USER_REQUEST>...</USER_REQUEST>` is unwrapped and trailing
  `<ADDITIONAL_METADATA>` / `<USER_SETTINGS_CHANGE>` envelopes are
  dropped. `PLANNER_RESPONSE` emits assistant text and `tool_call`
  records; `GENERIC` emits `tool_output` records.
- **Native title and cwd:** read-only lookup in
  `~/.gemini/antigravity-cli/conversation_summaries.db`
  (`conversation_summaries.title` and the first `file://` URI in
  `workspace_uris`), with `annotations/<conversation-id>.pbtxt`
  (`title:"..."`) as a title fallback; otherwise a labeled request
  excerpt.
- **Refresh:** each scan reads the summaries again and reparses the
  logs whose title, workspace, or parent changed, so a summary written
  after the transcript, or a rename, shows without the log changing,
  and a late workspace applies project exclusions. A database that
  cannot be read, or has disappeared after being read, is reported and
  the indexed titles and workspaces are kept. While exclusions are
  configured, conversations not yet indexed wait until it can be read,
  because their workspace is unknown.
- **Relationships:** `parent_conversation_id` and `nesting_depth > 0`
  (sidechain) from `conversation_summaries.db` are preserved verbatim.
  Nothing is inferred from timing or text.
- **Continuation (validated from `agy --help`):**
  - Resume: `agy --resume {id}`
  - Fork: unavailable via CLI (`/fork` is an in-session slash command
    only; no validated native CLI fork flag exists)
  - Clean session: `agy` (launched in the recorded cwd)
- **Open elsewhere:** an open conversation holds a lock on
  `<home>/presence/<conversation id>.lock`. Trailmark looks for it in
  `/proc/locks` (Linux) and never takes it. This is not documented by the
  provider.
- **Unavailable:** native CLI fork, and provider memory-store browsing
  (Antigravity uses workspace rules files rather than a separate memory
  store).

## Prepared commands

The session ID and directory come from log content. If either one, or a
provider home, contains a control character (C0 including newline and
tab, DEL, or C1) or a bidirectional control (U+202A to U+202E, U+2066
to U+2069), Resume, Fork, and Clean session are unavailable and the
sheet says which value is affected. The value is not stripped or
escaped, because that would target another directory or session.

A session ID that starts with `-` makes Resume and Fork unavailable:
quoting it for the shell would not stop the agent reading it as an
option. Clean session does not use the ID and is unaffected.

## Injected user text

The tools record some of their own text as user messages. It stays in
the transcript and search, but is never used as the session purpose or
the latest exchange. Recognized forms, matched case-insensitively at
the start of the message:

- Whole tags: `<system-reminder>`, `<command-name>`,
  `<command-message>`, `<local-command-caveat>`,
  `<local-command-stdout>`, `<local-command-stderr>`,
  `<environment_context>`, `<instructions>`, `<user_instructions>`,
  `<turn_aborted>`, `<recommended_plugins>`, `<task-notification>`
- Phrases: `This session is being continued from a previous
  conversation that ran out of context`, `# AGENTS.md instructions`,
  `AGENTS.md instructions`, `Caveat: the messages below`
- Entire message: `[Request interrupted by user]`,
  `[Request interrupted by user for tool use]`

Any other text counts as the user's own, including text that starts
with `<`. The list is shared by all providers.

## Memory stores (observed 2026-10-16)

The Memories view (`m`) reads these layouts read-only. They are
observations from one installation, not a universal storage contract:
unfamiliar structure falls back to whole-document browsing instead of
hiding readable content. Files over 2 MiB are shown in a visible
truncated state with their readable prefix. No memory file is ever
written, and no git command is run against a memory store.

### Claude Code memory

- **Location:** `~/.claude/projects/<project>/memory/` (or a directory
  named in `autoMemoryDirectory`), containing `MEMORY.md` plus topic
  notes. All `*.md` files are walked recursively; dot-directories and
  `.git` are skipped, directory symlinks are not followed (see
  Symlinked folders below), and a file
  symlink whose target escapes the approved root is reported as
  outside-root and never read.
  A projects root with no project `memory/` folder that holds Markdown
  notes directly is read as a notes directory of its own. Its immediate
  subfolders that are Claude project folders (the name starts with `-`,
  or the folder directly contains a `.jsonl` file) are not walked, and a
  file link into one is not followed; other subfolders are read.
  A whole Claude home (a root that directly contains a `projects`
  folder, not a symlink, with Claude project folders in it) reads
  `projects/*/memory` as project stores, with their project association
  and exclusions. A walk of the home's loose notes never enters
  `projects`, or a project folder at any depth.
- **`MEMORY.md`** is the *index* category: one whole-document entry.
  Markdown links to sibling notes resolve to those notes' entries;
  missing targets stay unresolved and URLs stay external text.
- **Other notes** are the *note* category. Optional `---` frontmatter
  is parsed with a tolerant subset parser (top-level `key: value` and
  one level of nested maps, flattened as `metadata.type`); an unclosed
  block is treated as body text, not an error. Title falls back
  name → first H1 → filename. `description`, `type` (or
  `metadata.type`), and `originSessionId` are preserved when present.
- **Project:** an indexed Claude session recorded in the same project
  directory supplies the recorded cwd (evidence
  `session-association`). When the index has no such session (for
  example after an exclusion removed its rows), a bounded peek at
  that project directory's session logs (at most 3 regular
  `.jsonl` files, each at most 256 KiB / 100 lines) supplies the
  same recorded cwd. When the project directory holds no session
  logs either, the encoded directory name is decoded against the
  filesystem (evidence `directory-name`): a reading is accepted
  only when exactly one existing directory encodes to the name.
  Without any of these, the project is Unknown rather than guessed.

### Codex memory

- **Location:** `~/.codex/memories/` (`$CODEX_HOME/memories` when set).
- **`MEMORY.md`** is *consolidated*: split at H1 headings (a non-empty
  preamble is kept). Section identity is canonical path + heading path
  + occurrence index, so repeated headings stay distinct. Referenced
  rollout-summary filenames become note references; a section takes
  its project from the referenced rollout summaries' recorded cwd
  (evidence `rollout-header`), or stays Unknown.
- **`memory_summary.md`** is the *overview*: split at H2, labelled
  global rather than assigned to one project.
- **`raw_memories.md`** is *raw*: split at headings of the form
  ``## Thread `<id>` ``, with the thread ID read from the backticks; any
  other heading stays part of the thread it is in. A section takes the
  recorded cwd of the rollout summaries with exactly that thread ID in
  the same memory root (evidence `rollout-header`); if they disagree,
  or there is none, it stays Unknown.
- **`rollout_summaries/*.md`** are *supporting*: a leading
  `key: value` header (`thread_id`, `updated_at`, `rollout_path`,
  `cwd`) is parsed before the first heading; the recorded cwd is the
  project (evidence `rollout-header`) and `updated_at` the recorded
  time.
- **`extensions/*/notes/*.md`** are supporting;
  `extensions/*/instructions.md` and everything under `skills/` are
  skipped entirely, as is `.git`. Any other root-level `.md` file is a
  supporting whole-document fallback.
- Non-UTF-8 content is replaced with the replacement character and
  noted on the document; CRLF and a leading BOM are tolerated.

### Symlinked folders

Directory symlinks inside a store are never followed, and nothing in
their targets is read. Source status lists each one with its resolved
target, or says that it is broken or loops; the source itself still
loads. A link or target covered by an exclusion is not mentioned.
Adding the target as a memory root is suggested only where that reads
it as intended: a Claude memory folder or a subfolder of one (its
notes are then not tied to a project), the `memory` subfolder of a
linked Claude project folder, a whole Codex `memories` folder,
or an extension's `notes` folder. A linked `rollout_summaries` folder
is reported without that suggestion, because summaries read outside a
memories directory lose their recorded project.

## Shared guarantees

- Source logs are opened read-only and never written.
- Parsers tolerate malformed lines, truncated final records, and
  unknown fields: bad records are counted, the session is marked
  partial, and other sessions still index.
- Indexing and browsing make no network requests.

## Recorded Overview metadata (2026-10-16)

The Overview keeps these details after the purpose and conversation excerpts.
They describe source records, not the current repository or a running process.
Missing fields remain unavailable; a recorded zero is retained. The original
session list stays purpose/project-first.

| Detail | Codex | Claude Code | Antigravity (`agy`) |
| --- | --- | --- | --- |
| Models and reasoning efforts | Distinct `turn_context.model` and effort values | Distinct assistant `message.model` and recorded effort values | Distinct `PLANNER_RESPONSE.model`; reasoning effort unavailable when not separately recorded |
| Git context | `session_meta.git` branch, commit hash, repository URL | Recorded `gitBranch`; no inferred commit or remote | Unavailable (not recorded in transcripts) |
| Token usage | Latest cumulative `event_msg.token_count.info.total_token_usage` or `token_usage_record.thread_token_usage` | Usage aggregated across unique assistant response identities; repeated snapshots replace/merge fields rather than adding another response | Aggregated across unique `PLANNER_RESPONSE.step_index` values (`input_tokens` + `cache_read_tokens`, `output_tokens`); repeated snapshots replace rather than sum |
| Latest-turn outcome | Recorded task start, completion, interruption, or error; supplied `duration_ms` | Assistant stop reasons and explicit error/duration records when available; tool-use stops are not completed turns; local commands, `!` shell commands and other injected user text leave the outcome unchanged; a custom slash command starts a turn, recognized by the `isMeta` prompt recorded right after it | `PLANNER_RESPONSE` text completion without tool calls, tool/user handoffs without completion, or recorded `ERROR` / `ERROR_MESSAGE`; duration unavailable |
| Recorded work | Deduplicated completed item events: successful file-change paths, command count, failure count and latest command/exit status | Unavailable when equivalent structured evidence is absent | Unavailable (tool outputs lack structured call-correlation IDs) |

Codex custom-tool calls use `input`, whereas function calls use `arguments`.
Both inputs are retained as transcript text and become searchable after
reindexing. This fixes tool entries that previously contained only a name.

Input tokens are normalized to include cache reads and cache writes. Codex
supplies cumulative input directly; Claude supplies uncached input plus cache
read and creation counters. If those components are incomplete, preserve the
known components without inventing a total. Reasoning/thinking tokens, when
reported, are an output subset. Never sum repeated cumulative snapshots,
add cache/reasoning subsets twice, or combine parent and child totals into a
supposed exclusive session measurement. Usage scope text qualifies inherited
history and incomplete data. These are recorded token counts, not calculated
billing amounts.

A new turn start invalidates a previous completion label. A token-limit stop
is interrupted, and a start/tool handoff without a later completion is labeled
as having no completion recorded. A completed turn is explicitly distinguished
from successful completion of the user's task. Missing duration does not fall
back to wall-clock time between the first and last log entries.

Recorded work is collapsed until `e` is pressed with Overview focused. File
paths come from successful structured change events, not prose mentions;
commands come from structured completion events, not duplicate transcript
outputs. The summary retains up to 100 distinct file paths and 1,000 characters
of the latest command, with a truncation indicator. Failure totals remain
unknown if an observed command lacks a usable outcome. Recorded work is not
an exhaustive repository diff or proof that those files still exist.

Metadata lives in the derived SQLite cache through an additive migration.
A newer parser version (currently 5) forces unchanged native logs to be
reindexed at the next scan; no source files are rewritten and no manual cache deletion is required.
