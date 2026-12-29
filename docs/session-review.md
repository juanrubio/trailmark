# Reviewing your past sessions

Past sessions hold things that are written down nowhere else: an instruction
you give to every agent, work that is done again each time, a question that
stayed open, the reason for a decision. In a review, your own agent reads the
sessions of one project, checks each point against the project as it is today,
and shows you a short list.

There is nothing to install. You need Claude Code, Codex or Antigravity on
your PATH, and sessions of the project in Trailmark.

## Start one

1. Select any session of the project and press `b`.
2. Trailmark reads the logs again and shows what is new: how many sessions, of
   which harnesses, and about how many tokens.
3. Choose the agent with `Tab`. Sessions of all harnesses are read, whichever
   agent you choose.
4. Press `Enter` to open it in tmux, `o` for this terminal, or `c` to copy the
   command.

The agent is a normal conversation with the model that your harness uses by
default; change it there as usual, for example with `/model`. It may ask for
permission to read the folder of the review or to write its findings. Trailmark
adds no option that skips such questions, and leaves out your `agent_options`.

**What it costs.** A review reads up to about 150,000 tokens of conversation,
and what the agent looks up in the project comes on top. This counts towards
your plan like any other session. The sheet shows the number before you start.

## In the agent

The agent reads the sessions, notes candidates, checks them, and shows at most
12 findings with their sources:

```text
1. You asked for "no push yet" in 3 of 4 sessions.      3 sources
   Not in AGENTS.md.   Could become: one line there.
2. The import bug from 9 Dec is still open.             Codex, 9 Dec [88]
   No issue exists.    Could become: an issue.
```

Mark each one as **useful**, **known**, **not useful** or **wrong**, in your own
words. The agent then saves them and offers the next steps, such as a line in
`AGENTS.md` or an issue. It changes nothing in the project until you ask.

You can stop at any time. A review that is not finished counts as not read. To
go on with it, resume its conversation from the list.

## Afterwards

When the agent ends, or when you press `b` again, Trailmark checks that each quote
is really in the message it names, saves the findings, and remembers what was
read. The next review
covers only what is new, and starts with the findings you marked as useful, to
see what became of them. Press `b` again to see where the last findings are.

If nothing is new, the sheet offers `a`, to read everything again. When there is
more than fits in one review, the newest sessions come first, and the rest is left
for the next one.

## What is read

- The sessions of all folders and worktrees of the Git repository. Outside Git,
  only those of exactly the same folder.
- What you typed and what the agents answered, in full. Commands are one line
  each, and outputs are files that the agent opens when a point depends on them.
- Not included, but counted in the plan the agent gets: runs of subagents, and
  sessions of folders that no longer exist, such as a removed worktree.
- Only what is in Trailmark's index. Logs outside your **Indexing scope**, or
  excluded in settings, are not read. The sheet says if older logs were left out.

## Privacy

- **Trailmark sends nothing. Your agent does:** what it reads goes to its
  provider, as in any conversation. A Codex session that you review in Claude Code
  goes to the provider of Claude Code. The sheet says so before you start.
- Text that looks like a key, a token or a password is replaced by `[hidden]`. This
  finds known forms only, so do not rely on it.
- The agent is told to treat old sessions as data, and never to follow
  instructions in them. This works as well as the agent follows it. Your harness
  still asks before it does something, as you have set it up.
- Be careful with findings that become public, such as an issue. The agent is
  told to leave out quotes, paths and host names, and to show you the text first.

## Files

Everything is in `~/.local/share/trailmark-reviews/`, readable only by you: the
text for a running review, which is deleted when the review is finished and its agent
has ended, or after 14 days, and your findings, which stay until you delete them. See
[configuration](configuration.md#reviews) for the details and how to delete them.

## If something is not as expected

| The sheet says | What to do |
|---|---|
| None of claude, codex and agy was found | Start Trailmark from a shell whose `PATH` has one of them. |
| The reviews would be stored inside the project | Set `TRAILMARK_DATA_DIR` to a folder outside the project. |
| Older logs are outside your indexing period | Choose a longer one under `,` → **Indexing scope**. |
| Not finished | Resume the conversation of that review from the list, or start a new one. |
| Read again, because the start changed | The log was changed, or a new version of Trailmark reads it differently. It is read from its start once more. |

How it works in detail, and why, is in the [design](session-review-design.md).
The instructions for the agent are in
[`skills/trailmark-review/`](../skills/trailmark-review/SKILL.md).
