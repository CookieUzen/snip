# Snip — design notes

*Working design notes. Backend phase. Last updated: schema v1.*

## Core thesis

The app is about **starting, not doing**. The unit of success is showing up,
not finishing. Planners fail for ADHD brains because plans become expectation
walls, finishing gives no felt satisfaction, and date-sorted views manufacture
fake deadlines. The fix: every snippet is named so it can be **started in 2
minutes**; a sitting counts the moment it begins; the timer never interrupts.
The app must never become a creditor: no overdue, no guilt, no red badges.

**Snippet sizing philosophy:** a snippet should be *finishable in one
sitting*. Snippets are sized small enough to chew; big work enters as a
board whose snippets are all one-sitting-sized. If a snippet turns out too
big anyway, the finish-and-split flow is the fallback that breaks it up
further. Counterargument considered and rejected: attention and circumstance
(rain, phone calls) can break any sitting regardless of sizing, so one could
treat re-starts as normal rather than a sizing signal. This design treats
them as a signal instead: the tools that respond to it (splitting) are the
same tools that respond to success. The difference lives entirely in the
client's presentation; the data model is indifferent.

## Vocabulary (frozen)

| Term       | Means                                                            | Schema name |
|------------|------------------------------------------------------------------|-------------|
| **Snip**   | the app. Snip big things into snippets; starting is one motion.  | —           |
| **snippet**| one post-it, small enough to start in 2 minutes                  | `snippet`   |
| **board**  | a folder of snippets                                             | `board`     |
| **pinned** | tagged for today                                                 | `pinned_date` |
| **sitting**| one attempt at a snippet; counts the moment it starts            | `sitting`   |
| **finish** | judge that a chunk was done; names the sitting that finished it  | `finish_sitting_id` |
| **archived**| don't-want-it-around: dropped, cleared away, or mistake          | `archived`  |

Schema and API names use these terms. Renaming user-facing copy must never
require a schema migration — but since schema and vocabulary are the same
words here, the vocabulary itself is frozen.

## Data model (v1 — settled)

```
board:    id, name
snippet:  id, parent_id?, board_id?, repeating, finish_sitting_id?,
          archived, created_at, pinned_date?, due_date?
sitting:  id, snippet_id (NOT NULL), start_time, end_time, archived
```

- **Timestamps**: TEXT ISO-8601 UTC (`...Z`), GLOB-checked. Date-only columns
  (`pinned_date`, `due_date`) are bare `YYYY-MM-DD` strings — no time, no
  timezone semantics. Clients own all calendar math (local days); the server
  stores UTC and does no day-math.
- **Events vs state**: sittings are immutable *events* (append-only; the
  client owns timing entirely and posts the record complete, with start and
  end). Everything on snippet is *state*, editable per the freeze rules below.
- **No daily/summary tables.** Day grids, counts, and streaks are derived by
  query at read time. At single-user scale this is free. If it ever isn't:
  measure first (`EXPLAIN QUERY PLAN`), then index, then — last resort —
  materialize.

## Key invariants

1. **Finishing = naming the sitting that finished it.** `finish_sitting_id`
   set means finished; NULL means active. "No finish without a sitting" is
   therefore *structurally impossible* (FK), and the finish date is always
   readable via the join — recorded, not inferred, and it can name any
   sitting (not necessarily the last one chronologically).
2. **One finish per snippet, ever.** Unfinish = set the FK back to NULL
   (misclick recovery); the sittings stay on the record.
3. **Two axes on snippet:**
   - *finished* = `finish_sitting_id IS NOT NULL` — completion judgment.
   - *archived* = "don't want it around" — dropped, cleared away, or mistake.
     A reversible visibility judgment; applies to sittings too (accidental
     starts). Combinations: finished+archived = done and cleared away;
     unfinished+archived = had sittings, dropped, history kept.
4. **FK cycle, deliberately**: `snippet.finish_sitting_id → sitting →
   snippet`. This is a distinguished-reference pattern (like a thread's
   latest message). Consequence: creating a finished snippet is a two-step
   store flow — insert snippet, insert sitting, set the pointer.
5. **Freeze matrix** — TODO, must be settled before the store layer:
   - finished snippet: fully frozen (no rename, no re-pin, no new sittings).
   - archived snippet: ??? (reversible — but rename/re-pin allowed?)
   - active snippet: everything editable.
6. **`repeating` is a client hint only.** The server stores it, never acts
   on it. The client decides: on finishing a repeating snippet, spawn a
   fresh snippet (same name, `parent_id` → the old one) and keep going.
   The server only ever sees ordinary creates — no schedules, no respawn
   logic. Progress is per-snippet, never per-chain; chains may never
   converge, and that's fine.
7. **Deletes** — reserved decision: two defensible policies are (a) delete
   only snippets with no sittings, archive the rest, or (b) archive-only,
   no deletes at all. Must be settled before the API.

## Query patterns (conventions)

- **Half-open ranges for day queries**: `start_time >= 'X' AND
  start_time < 'X+1'` — index-friendly, no boundary bugs. Never wrap an
  indexed column in a function (`date(col) = ...` defeats the index);
  reshape the constant instead.
- **NULL never equals anything** — `IS NULL` / `IS NOT NULL` always.
- **CHECK treats NULL expressions as pass** — validation must say
  `col IS NULL OR (... IS NOT NULL AND ...)`.
- Client computes local-day windows and sends them as UTC ranges; the
  server's day queries stay timezone-dumb.

## Stack decisions (and why)

- **net/http stdlib** (Go 1.22+ ServeMux with method/path patterns), no
  framework: handlers are plain `http.HandlerFunc`, portable to a router
  library later if ever needed. All routes registered on one mux in
  main.go — the wrap point for future auth middleware.
- **modernc.org/sqlite** — pure Go, no cgo, one static binary; pragmas
  (foreign_keys ON, WAL, busy_timeout) set per connection in code, never
  in the schema file.
- **No ORM** — 3 tables, hand-written SQL in one store layer. The store
  layer is the portability seam if the database ever changes (unlikely;
  SQLite *is* the deployment story: single binary + data volume).
- **No NoSQL** — the domain is entities with identity, relationships, and
  integrity rules; that is what relational databases are for.
- **Auth: deferred.** Single-user, bind to localhost/LAN. Session-token
  middleware later is a wrapper around the mux, not a redesign.
- **Docker + devenv** for deploy and dev, mirroring the repo root config.

## Deferred / open questions

- Freeze matrix (invariant 5) — before store handlers.
- Delete policy (invariant 7) — before the API.
- Multi-user = user_id column + scoping (only if ever needed).
- The client: SvelteKit PWA, three-page UI (Today / pile / Summary),
  task widget with swipe gestures, quick-add input. Designed when the
  backend is done.
