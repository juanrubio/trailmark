# Benchmarks (PRD section 9)

## Current measurements (small corpus)

Measured 2026-12-24 on the same development machine as the historical
run below (Intel Xeon E5-1620 v2 @ 3.70 GHz, 8 cores, 39 GiB RAM),
Linux 7.0.0-48-generic x86_64, Go 1.27.2. The machine was running
other builds at the same time (load average 4 to 8), so treat the
timings as approximate.

Corpus: **1,000 synthetic sessions, 68,246,771 bytes (65 MiB)** of
JSONL, of which 50 MiB is the single large transcript. Ordinary
sessions have 24 messages each. Index size: 160,452,608 bytes.

| Metric | Measured | Provisional target | Verdict |
| --- | --- | --- | --- |
| Cold indexing | 4.2 s wall-clock | report only | Recorded |
| Peak RSS during cold indexing | 112 MiB | report only | Recorded |
| Cached list opening | 9 ms | 2 s | Pass |
| Selection-to-overview p95 (100 changes) | 0.46 ms | 100 ms | Pass |
| Warm search p95 (100 queries) | 945 ms (378 ms before prefix matching) | 200 ms | **Missed** |
| 50 MiB transcript first viewport (200 messages) | 31 ms | 1 s | Pass |

### Before and after the indexing and search fixes

The same corpus, indexed and searched once with the build before these
changes (`5d9c28d`) and once after them. Each of ten queries ran once
over all 1,000 sessions, returning up to 50 groups; match counts were
identical.

| Metric | Before | After |
| --- | --- | --- |
| Cold indexing | 20.5 s | 4.2 s |
| Search, median of 10 queries | 3.1 s | 155 ms |
| Search, slowest of 10 queries | 4.1 s | 219 ms |
| Index size | 160,452,608 bytes | 160,452,608 bytes |

Upgrading the index built by the earlier version took 2.6 s on open.
The upgrade copies the stored messages, so the file grew from 160 to
235 MB; the freed pages are reused by later indexing.

### Prefix matching

Unquoted terms of two or more characters now match the start of words,
so the same query finds more messages. Measured on the same corpus
and index, five runs per query, median, all 1,000 sessions, up to 50
groups; load average 4 to 6.

| Query | Exact words | Matches | Prefix | Matches |
| --- | --- | --- | --- | --- |
| `upload` | 201 ms | 237 | 490 ms | 969 |
| `benchmark` | 184 ms | 230 | 560 ms | 968 |
| `deployment worker` | 117 ms | 77 | 621 ms | 3,128 |
| `"search index"` (quoted, unchanged) | 23 ms | 26 | 21 ms | 26 |
| `de` | 1 ms | 0 | 551 ms | 962 |
| `se` | 2 ms | 0 | 1.0 s | 3,557 |
| `re` | 1 ms | 0 | 2.2 s | 3,558 |
| `re de` | 1 ms | 0 | 2.3 s | 3,327 |

Match counts are totals over the groups returned. The benchmark
tool's warm search p95 rose from 378 ms to 945 ms. Short prefixes
that begin common words are the slow case. The index has no FTS5
prefix index.

Searching inside the 2,382-message transcript takes 5 to 140 ms.
Highlighting tokenizes the loaded messages again, in the background.
For 200 messages of this transcript, which average 47 KB (9.4 MB in
all), that took 0.7 to 1.4 s, and up to 4 s for short prefixes. It is
proportionally faster for messages of ordinary size.

### Terms looked up in the text itself

A term without letters or digits, or in a script that puts no spaces
between words, is not in the index; the search reads the messages in
scope instead. Measured on a newly generated corpus of the same size,
all 1,000 sessions, up to 50 groups, three runs per query, median, load
average 4. The second column repeats the queries after adding symbols,
Japanese text and terminal color codes to most messages.

| Query | No message matches | 3,242 matches |
| --- | --- | --- |
| `->` | 173 ms | 524 ms |
| `検索` | 161 ms | 541 ms |
| `検索api`, with Latin letters | 234 ms | 602 ms |

For comparison, `retry` alone, which the index answers, took 465 and
431 ms on the same two corpora (863 matches), and `retry ->`, with both
kinds of term, 719 ms where 606 messages matched. The time grows with
the amount of text in scope. Searching inside the large transcript this
way takes 100 to 300 ms.

## Large archive (10,000 sessions)

Measured 2026-12-24 on the same machine, with the corpus and index on
its home disk and other builds running (load average 3 to 6): 10,000
synthetic sessions, 1,529,812,278 bytes (1.42 GiB) of JSONL. One run.

| Metric | Measured |
| --- | --- |
| First scan | 9 min 8 s wall-clock, 2 min 39 s CPU |
| Next scan, nothing changed | 1.2 s |
| Index size | 3,684,806,656 bytes (3.4 GiB) |
| Cached list opening | 93 ms |
| Search `upload`, all sessions | 8.3 s |
| Search `deployment worker`, all sessions | 9.8 s |
| Search `"search index"`, all sessions | 0.3 s |
| Search `->`, which reads every message | 4.1 s |

Each query ran once, in this order. The corpus vocabulary has 256
words, so a common word matches far more messages than in real logs.
The 200 ms search target is missed at this size too.

## What users should expect

Indexing and search costs depend on transcript sizes, message counts,
and disk speed, not session count alone. The large archive above took
minutes, where the multi-hour cold scan recorded below was measured
when every save read the whole search table. These are single runs on
one machine: do not read them as an estimate for another collection.

First-run scope choices now let users defer unindexed files older than
7 or 30 days, based on file modification time, or choose All history.
This reduces work when the collection contains many older files; it does
not accelerate included files. A recently modified long transcript can
still take substantial time. The progress indicator reports activity and
counts, not a percentage or ETA. Esc cancels while retaining completed
index entries. Expand coverage later in Sources and settings.

Unchanged indexed logs are skipped on subsequent scans, and cached
browsing does not wait for a rescan. Content search runs in the
background and can be cancelled with Esc.

## Historical measurements (10,000 sessions, 2026-10-15)

These figures predate the changes above; see [Large
archive](#large-archive-10000-sessions) for current ones. Measured at Phase 4 commit `e42ba02` plus the
uncommitted Phase 5 tree, on Linux 7.0.0-38-generic. The corpus and
index live outside the repository (`~/bench-trailmark`) and are never
committed. Cold indexing used about 2 h 18 min of CPU time (not
wall-clock duration); opening the cached list took 103 ms.

### Corpus

Generated with `go run ./cmd/trailmark-bench -dir ~/bench-trailmark
-sessions 10000 -gib 1.0`: 10,000 synthetic sessions split across
the Claude Code and Codex layouts, 1.19 GiB of JSONL total, 24
messages per ordinary session, and one 50 MiB transcript
(`rollout-bench-big.jsonl`, 52,439,097 bytes, 2,382 messages).
Message text is synthetic filler from a 256-word vocabulary, which
makes common query terms match a far larger share of messages than
in real logs; search numbers below are therefore worst-case for
match density, on top of the design costs noted there.

### Results

| Metric | Measured | Provisional target | Verdict |
| --- | --- | --- | --- |
| Cold indexing, 10,000 sessions / 1.19 GiB | ≈ 2 h 18 min CPU (single-threaded; process CPU time when the scan phase completed) | report only | Recorded; very slow, see below |
| Peak RSS during cold indexing | not recorded (the combined generate+measure run was superseded before printing) | report only | Missing; re-measure with a future run |
| Derived index size | 2.9 GiB for a 1.19 GiB corpus | report only | Full message text is stored twice (messages table plus FTS copy) |
| Cached list opening (10,000 sessions) | 103 ms | 2 s | Pass |
| Selection-to-overview p95 (100 changes) | 0.89 ms | 100 ms | Pass |
| Warm search p95 (100 queries) | not obtained; per-query latency is minutes (see below) | 200 ms | **Missed by orders of magnitude** |
| 50 MiB transcript first viewport (200 messages) | 8.8 ms | 1 s | Pass |

### Warm search: what happened

Two full 100-query measurement loops were started and aborted
(after roughly 3.5 and 2 CPU-hours respectively) because
individual scoped queries over the 2.9 GiB index take on the
order of minutes with the CGo-free `modernc.org/sqlite` driver.
A subsequent bounded probe was also stopped once the conclusion
was unambiguous. No honest p95 exists, so none is reported.

Contributing factors, in estimated order:

1. Exact per-session match counts (a Phase 4 correctness
   requirement) force posting-list scans for every matching
   session, chunked across all 10,000 scoped paths.
2. The pure-Go SQLite driver is far slower than C SQLite for
   FTS5 insertion and bm25 scoring; cold indexing averaged
   roughly 0.15 MB/s.
3. The synthetic vocabulary inflates match density far beyond
   real logs.

### Target disposition (as recorded then)

- List (2 s), overview (100 ms p95), and viewport (1 s) targets
  are met with wide margins at the full corpus scale and are
  adopted as regression thresholds.
- The 200 ms warm-search target is **not met** and is not
  recalibrated to the measured minutes: that would ratify an
  unusable interaction. It stays as the design target, with the
  gap recorded here. Likely remediation, in order: compute
  match counts only for displayed groups; narrow the default
  search scope to the active window; evaluate the CGO SQLite
  driver or an external-content FTS layout to halve index size.
  None of that is implemented in Phase 5.
- Cold indexing has no target; the recorded duration and the
  2.9 GiB derived size are the baseline any driver or storage
  change must beat.

## Reproducing

```bash
go run ./cmd/trailmark-bench -dir <dir> -sessions 1000 -gib 0.0625
```

This takes well under a minute. Generation and measurement re-execute
as separate processes so peak RSS reflects indexing only.
`-skip-generate` reuses a corpus; `-skip-index` reuses an index for
warm metrics only. The historical corpus used
`-sessions 10000 -gib 1.0`.

## Formatting Markdown

Measured 2026-12-29 on the same machine, load average about 3. Opening a transcript of 200 messages and drawing its first screen, with
synthetic Markdown of every kind, on 8 cores; and moving to another
session whose overview shows three texts of 20 KB. Before is plain
text, as in version 0.9.0.

| | Before | Formatted | With 2 cores |
| --- | --- | --- | --- |
| 200 KB of text | 13 ms | 38 ms | 58 ms |
| 1 MB of text | 42 ms | 129 ms | 251 ms |
| Next session | 8 ms | 24 ms | |
| A key in an open transcript | 2.3 ms | 2.5 ms | |

Each message is formatted once for each width, and the messages that a
transcript loads together are formatted in parallel. One message takes
at most about 0.1 s: a text that would take longer is shown as its
source.

```bash
go test ./internal/tui -run XXX -bench 'FirstFrame|OverviewSelection|TranscriptKeypress'
```
