# How to write findings.md

Trailmark reads this file, so keep the headings and the words before the
colons in English and as they are here. Write the rest in the language of the
user.

```markdown
Status: open

## Read

- sessions/01-1.md
- sessions/01-2.md

## Candidates

- repeated instruction: 1 [14] "no push yet", 3 [2] "don't push"

## Findings

### 1. You ask for no push in every session

Kind: repeated instruction
Mark: useful
Source: 1 [14] "no push yet"
Source: 3 [2] "don't push"
Checked: AGENTS.md says nothing about it
Could become: one line in AGENTS.md

Free text, if one sentence is not enough.

## Dropped

- The import bug: fixed on 9 Dec

## Earlier findings

- The lamp in the hall: done since 12 Dec

## Could not check

- Whether an issue exists: the list of issues could not be read
```

- **Status** is the first line: `open`, or `finished` when the user has marked
  the findings.
- **Read** has one line for each file in `sessions/` that you read to its end,
  with the name of the file and nothing else. Leave out a file that you did not
  read, or only in part. The next review starts there.
- **Candidates** are your notes. Remove them before the end.
- **Kind** is one of: repeated instruction, repeated work, pattern, loose end,
  unwritten knowledge, out of date.
- **Mark** is empty until the user gives it: useful, known, not useful, wrong.
- **Source** has one line for each place: the number of the session, the
  number of the message in brackets, and a quote from it, word for word and
  as short as possible. Use `…` for words you leave out. Trailmark compares it
  with the message. A finding without a source is not shown to later reviews,
  so give the place that led you to it, even if you found it in the project.
- **Dropped**, **Earlier findings** and **Could not check** come after the
  findings, with one line for each point.
