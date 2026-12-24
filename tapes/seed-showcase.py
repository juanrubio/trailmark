#!/usr/bin/env python3
"""Write fictional native sessions to a fresh recording workspace."""

import json
import sqlite3
from datetime import datetime, timedelta, timezone
from pathlib import Path
import sys


def write_jsonl(path, records):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("".join(json.dumps(record) + "\n" for record in records))


def seed_memories(claude_root, codex_home):
    """Notes that the agents would have saved about the same projects."""
    harbor = claude_root / "harbor" / "memory"
    harbor.mkdir(parents=True)
    (harbor / "MEMORY.md").write_text(
        "# Harbor memory index\n\n- [Wait for state, not time](wait-for-state.md)\n")
    (harbor / "wait-for-state.md").write_text("""---
name: Wait for state, not time
description: Checkout tests wait for the receipt state
metadata:
  type: feedback
---

# Wait for state, not time

Checkout tests wait for the **receipt state**. A fixed timeout hides the
race with the payment callback.

- Use `waitForReceipt()` in every checkout test.
- Keep the callback stub in `tests/support/payments.ts`.
""")
    fieldnotes = claude_root / "fieldnotes" / "memory"
    fieldnotes.mkdir(parents=True)
    (fieldnotes / "release-steps.md").write_text("""---
name: Release steps
description: Order of the release checks
metadata:
  type: project
---

# Release steps

1. Bump the version and update the changelog.
2. Run the smoke tests on the release build.
3. Keep the previous build ready for a rollback.
""")
    memories = codex_home / "memories"
    memories.mkdir(parents=True)
    (memories / "MEMORY.md").write_text("""# Atlas interface

Show keyboard shortcuts next to the action they trigger.

# Harbor uploads

Uploads are idempotent: reuse the key when retrying.
""")


def seed_agy(agy_home, conversations):
    """Antigravity keeps titles and workspaces in a separate database."""
    agy_home.mkdir(parents=True, exist_ok=True)
    db = sqlite3.connect(agy_home / "conversation_summaries.db")
    with db:
        db.execute("CREATE TABLE conversation_summaries (conversation_id TEXT, title TEXT,"
                   " workspace_uris TEXT, parent_conversation_id TEXT, nesting_depth INTEGER)")
        db.executemany("INSERT INTO conversation_summaries VALUES (?, ?, ?, '', 0)", conversations)
    db.close()


def seed(root):
    config_dir = root / "config"
    config_dir.mkdir()  # Refuse to overwrite an existing recording setup.
    codex_root = root / ".codex" / "sessions"
    claude_root = root / ".claude" / "projects"
    agy_home = root / ".gemini" / "antigravity-cli"
    codex_root.mkdir(parents=True)
    claude_root.mkdir(parents=True)
    (config_dir / "config.json").write_text(json.dumps({
        "theme": "green",
        "indexing_days": 0,
        "disable_default_roots": True,
        "roots": [
            {"provider": "codex", "path": str(codex_root)},
            {"provider": "claude-code", "path": str(claude_root)},
            {"provider": "agy", "path": str(agy_home / "brain")},
        ],
    }, indent=2) + "\n")

    # Relative dates keep the default seven-day overview populated on reruns.
    now = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(minutes=15)
    sessions = [
        ("codex", "atlas", 0, "Make search feel instant",
         "Add keyboard navigation to the command palette. Keep results fast and preserve the current selection.",
         "The palette now supports arrow keys, Enter, and Escape. Search is debounced and the selection stays stable while results update."),
        ("claude-code", "harbor", 1, "Fix the flaky checkout test",
         "Find out why the checkout test fails intermittently and make it deterministic.",
         "The test was racing the payment callback. It now waits for the receipt state instead of a fixed timeout."),
        ("agy", "atlas", 4, "Stop stalled sync requests",
         "The sync client hangs when the server stalls. Make it honour its timeout and stop cleanly.",
         "Each request now stops at the configured timeout, and the error names the call that was cancelled."),
        ("codex", "atlas", 24, "Add dark mode to the dashboard",
         "Add a dark palette with accessible text contrast and a saved theme preference.",
         "Dark mode is wired to the theme selector. The preference is saved and charts use the same semantic colours."),
        ("claude-code", "fieldnotes", 27, "Polish the onboarding flow",
         "Simplify the first-run checklist and make the next action clear.",
         "The welcome screen now has three short steps, a progress indicator, and a single primary action."),
        ("codex", "harbor", 48, "Retry failed background uploads",
         "Add bounded retries to the upload worker without duplicating completed uploads.",
         "The worker retries timeouts with exponential backoff and an idempotency key. It stops after three attempts."),
        ("claude-code", "fieldnotes", 72, "Document the release checklist",
         "Write a short release checklist covering versioning, smoke tests, and rollback.",
         "The release guide now includes the exact build commands, a smoke-test checklist, and the rollback procedure."),
    ]
    names = []
    conversations = []
    for number, (provider, project, hours, title, request, answer) in enumerate(sessions, 1):
        session_id = f"00000000-0000-4000-8000-{number:012d}"
        cwd = root / "projects" / project
        cwd.mkdir(parents=True, exist_ok=True)
        start = now - timedelta(hours=hours)

        def timestamp(seconds):
            return (start + timedelta(seconds=seconds)).isoformat().replace("+00:00", "Z")

        if provider == "codex":
            def event(kind, payload, seconds):
                return {"timestamp": timestamp(seconds), "type": kind, "payload": payload}

            def message(role, text, seconds):
                return event("response_item", {
                    "type": "message", "role": role,
                    "content": [{"type": "input_text" if role == "user" else "output_text", "text": text}],
                }, seconds)

            records = [
                event("session_meta", {"id": session_id, "timestamp": timestamp(0), "cwd": str(cwd),
                      "source": "cli", "git": {"branch": "feature/keyboard-search" if number == 1 else "main"}}, 0),
                event("turn_context", {"model": "gpt-6.1", "effort": "high", "cwd": str(cwd)}, 1),
                message("user", request, 5),
                message("assistant", "I will check the existing behaviour, make the change, and run the focused tests.", 15),
                event("response_item", {"type": "function_call", "name": "exec_command", "call_id": "demo-check",
                      "arguments": json.dumps({"cmd": "npm test -- --run", "workdir": str(cwd)})}, 90),
                event("response_item", {"type": "function_call_output", "call_id": "demo-check",
                      "output": "Tests: 24 passed. No failures."}, 100),
                message("user", "Keep the shortcuts visible so they are easy to discover.", 120),
                message("assistant", answer + " Shortcut hints are shown next to each action. All 24 focused tests pass.", 180),
                event("event_msg", {"type": "token_count", "info": {"total_token_usage": {
                    "input_tokens": 18400, "cached_input_tokens": 12800, "output_tokens": 2100,
                    "reasoning_output_tokens": 640}}}, 181),
                event("event_msg", {"type": "task_complete", "duration_ms": 180000}, 182),
            ]
            write_jsonl(codex_root / f"rollout-{session_id}.jsonl", records)
            names.append({"id": session_id, "thread_name": title})
        elif provider == "agy":
            def step(index, kind, seconds, **fields):
                return {"step_index": index, "source": "MODEL" if index else "USER_EXPLICIT", "type": kind,
                        "status": "DONE", "created_at": timestamp(seconds), **fields}

            write_jsonl(agy_home / "brain" / session_id / ".system_generated" / "logs" / "transcript_full.jsonl", [
                step(0, "USER_INPUT", 5, content=f"<USER_REQUEST>\n{request}\n</USER_REQUEST>"),
                step(1, "PLANNER_RESPONSE", 180, content=answer, model="gemini-4-neon-high",
                     input_tokens=5400, cache_read_tokens=3100, output_tokens=720),
            ])
            conversations.append((session_id, title, json.dumps([cwd.as_uri()])))
        else:
            def message(role, text, seconds):
                content = {"role": role, "content": text}
                if role == "assistant":
                    content.update({"id": f"demo-response-{number}", "model": "claude-sonnet-4-5",
                                    "stop_reason": "end_turn", "usage": {"input_tokens": 6200,
                                    "cache_read_input_tokens": 4100, "cache_creation_input_tokens": 0,
                                    "output_tokens": 980}})
                return {"type": role, "sessionId": session_id, "timestamp": timestamp(seconds),
                        "cwd": str(cwd), "uuid": f"demo-{number}-{seconds}", "isSidechain": False,
                        "gitBranch": "main", "message": content}

            write_jsonl(claude_root / project / f"{session_id}.jsonl", [
                {"type": "summary", "sessionId": session_id, "summary": title,
                 "timestamp": timestamp(0), "cwd": str(cwd)},
                message("user", request, 5),
                message("assistant", answer, 180),
            ])
    write_jsonl(root / ".codex" / "session_index.jsonl", names)
    seed_agy(agy_home, conversations)
    seed_memories(claude_root, root / ".codex")


if __name__ == "__main__":
    seed(Path(sys.argv[1]).resolve())
