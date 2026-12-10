# Snip — schema & data model

*What the tables are and the SQL rules they embody. Companion to
invariants.md (rules) and stack.md (tooling). Last updated: schema v1.*

## Data model (v1 — settled)

```
board:    id (INTEGER PK), name, archived (BOOLEAN)
snippet:  id (INTEGER PK), parent_id? (INT), board_id? (INT),
          repeating (INT 0/1), finish_sitting_id? (INT),
          archived (BOOLEAN), created_at (TEXT),
          pinned_date? (TEXT), due_date? (TEXT)
sitting:  id (INTEGER PK), snippet_id (INT NOT NULL),
          start_time (TEXT), end_time (TEXT), archived (BOOLEAN)
```

- **`INTEGER PRIMARY KEY`, not `INT PRIMARY KEY`.** Only the exact spelling
  `INTEGER PRIMARY KEY` makes the column a rowid alias: auto-assigned on
  insert, guaranteed NOT NULL, fastest possible lookup. `INT PRIMARY KEY`
  has the same type affinity but is an ordinary unique column — inserts
  without an explicit id fail (`NOT NULL constraint failed`). Verified
  empirically; no `AUTOINCREMENT` (unnecessary, and rowid reuse is
  impossible anyway in a no-delete world).
- **`BOOLEAN` in STRICT tables is real.** STRICT permits exactly six type
  names; `BOOLEAN` means "integer 0 or 1 only" — inserting 2 or `"no"` is
  rejected. So `archived BOOLEAN NOT NULL DEFAULT false` needs no
  additional CHECK. `repeating` stays `INT` with its CHECK because it may
  grow beyond a flag.
- **Timestamps**: TEXT ISO-8601 UTC (`...Z`), GLOB-checked. Date-only columns
  (`pinned_date`, `due_date`) are bare `YYYY-MM-DD` strings — no time, no
  timezone semantics. Clients own all calendar math (local days); the server
  stores UTC and does no day-math.
- **Events vs state**: sittings are immutable *events* (append-only; the
  client owns timing entirely and posts the record complete, with start and
  end). Everything on snippet is *state*, editable per the freeze rules in
  invariants.md.
- **No daily/summary tables.** Day grids, counts, and streaks are derived by
  query at read time. At single-user scale this is free. If it ever isn't:
  measure first (`EXPLAIN QUERY PLAN`), then index, then — last resort —
  materialize.

## Sync model

Every table carries `last_write_id` (INTEGER), stamped from the single
`sync_state` counter on every write. Clients pull deltas with
`WHERE last_write_id > cursor` — so a cursor value is only safe once
**every row with that id is visible together**. Consequence (see
store.md): one op = one bump, or one logical op = one transaction with
one bump. Never bump-once without a transaction.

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
- **Reads never bump** `last_write_id` — only writes do.
