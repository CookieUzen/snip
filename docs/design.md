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
board:    id (INTEGER PK), name, archived (BOOLEAN)
snippet:  id (INTEGER PK), parent_id? (INT), board_id? (INT),
          repeating (INT 0/1), finish_sitting_id? (INT),
          archived (BOOLEAN), created_at (TEXT),
          pinned_date? (TEXT), due_date? (TEXT)
sitting:  id (INTEGER PK), snippet_id (INT NOT NULL),
          start_time (TEXT), end_time (TEXT), archived (BOOLEAN)
```

- **`INTEGER PRIMARY KEY`, not `INT PRIMARY KEY`.** Only the exact spellings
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
   store flow, in one transaction — insert snippet (finish pointer NULL),
   insert sitting, update the pointer. SQLite never validates FK targets
   at CREATE time (only on writes), so the forward reference in the
   migration is harmless; no deferred pragmas needed for inserts.
5. **Freeze matrix — settled** (store layer enforces in Go, not SQL):
   - **Archived dominates.** While a snippet is archived, exactly one
     operation is allowed: **restore (unarchive)**. Everything else —
     rename, re-pin, due date, board move, parent move, finish,
     unfinish, new sittings, and archive/restore of its sittings — is
     frozen. Archive is a state that outranks finished/active, not a
     modifier stacked on them. Anything else you want to do to an
     archived snippet happens after restoring it.
   - **finished snippet**: rename ✗, re-pin ✗, due date ✗, parent move ✗
     (parent is part of the ledger — for repeating snippets it records
     the chain), finish is undone only via unfinish. Board move ✓
     (board is filing, like tags — moving between folders doesn't
     rewrite history). New sittings ✗.
   - **active snippet**: everything editable.
   - **Sittings freeze with their snippet, not with the world.** A
     sitting's own archive/restore stays available for sittings of
     active and finished snippets (accidental-start recovery); it
     freezes only when the owning snippet is archived.
   - Archiving a finished snippet is allowed (that is the normal path
     into the archived state).

   |             | rename | re-pin | due date | board move | parent move | archive/restore | finish/unfinish | new sitting |
   |-------------|--------|--------|----------|------------|-------------|-----------------|-----------------|-------------|
   | **active**  | ✓      | ✓      | ✓        | ✓          | ✓           | ✓ (archive)     | ✓               | ✓           |
   | **finished**| ✗      | ✗      | ✗        | ✓          | ✗           | ✓ (archive)     | unfinish only   | ✗           |
   | **archived**| ✗      | ✗      | ✗        | ✗          | ✗           | ✓ (restore ONLY)| ✗               | ✗           |

   Enforcement in the store layer is two orthogonal checks, not a
   2×8 table: (1) `if snippet.archived && op != restore → error`, as a
   gate in front of every snippet op; (2) the finished-freeze checks
   underneath, which only ever see active/finished snippets.
6. **`repeating` is a client hint only.** The server stores it, never acts
   on it. The client decides: on finishing a repeating snippet, spawn a
   fresh snippet (same name, `parent_id` → the old one) and keep going.
   The server only ever sees ordinary creates — no schedules, no respawn
   logic. Progress is per-snippet, never per-chain; chains may never
   converge, and that's fine.
7. **Deletes — settled: archive-only at the app layer.** No delete code
   path exists in the application. FKs stay at the default NO ACTION, so
   hard deletes fail loudly at the DB too. Manual CLI cleanup (dev garbage,
   botched imports) is the sanctioned maintenance hatch:
   `PRAGMA defer_foreign_keys = ON` inside a transaction, delete
   child-first, commit — the FK check runs at COMMIT and catches mistakes.
   Consequence kept deliberately: a sitting named by someone's
   `finish_sitting_id` cannot be deleted until the snippet un-finishes
   (FK back to NULL) — annoying in exactly the cases where annoyance is
   the right response.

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

## Layout (settled)

```
snip/
├── main.go              # wiring, mux, runs the server
├── sqlc.yaml            # out: internal/db, package: db
├── queries/             # sqlc input: one .sql per table, annotated
├── migrations/          # golang-migrate: NNNN_name.up.sql, up-only
└── internal/
    ├── db/              # GENERATED by sqlc — committed, never hand-edited
    └── worklog/         # domain rules; imports snip/internal/db
```

Naming conventions settled:

- Generated layer gets a **mechanism** name (`db`); handwritten layer gets
  a **domain** name (`worklog` — from the vocabulary table, not the tech).
  Never `models` / `core` / `common` / `utils`.
- `store` as a name was rejected: the package holds rules (finish,
  unfinish, archive semantics), not just data access.
- `internal/` used as the module-private flag. A single-binary backend has
  no external importers, so it buys little today — kept for consistency;
  it becomes load-bearing the moment a second binary appears.
- Singular table names (`board`, `snippet`, `sitting`) → sqlc generates
  `Board`, `Snippet`, `Sitting`.

## Stack decisions (and why)

- **net/http stdlib** (Go 1.22+ ServeMux with method/path patterns), no
  framework: handlers are plain `http.HandlerFunc`, portable to a router
  library later if ever needed. All routes registered on one mux in
  main.go — the wrap point for future auth middleware.
- **modernc.org/sqlite** — pure Go, no cgo, one static binary; pragmas
  (foreign_keys ON, WAL, busy_timeout) set per connection in code, never
  in the schema file. DSN form:
  `file:snip.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)`.
  `PRAGMA foreign_keys` is per-connection, which is why it lives in the
  DSN, not in migrations.
- **golang-migrate** for migrations. Versioned `NNNN_name.up.sql`,
  sequential numbering. **Up-only: no `.down.sql` files** — rollback means
  restore/rebuild, and SQLite's limited `ALTER` makes reverse DDL fiction
  anyway. `IF NOT EXISTS` banned inside migration files: migrations apply
  exactly once, and conditional DDL silently masks schema drift.
- **sqlc** for data access. `sqlc.yaml` at root; `schema: "migrations"`
  (safe only because downs don't exist — sqlc reads every `.sql` in the
  dir, and DROPs would clobber its view of the schema); `queries/` split
  one file per table; generated code **committed** at `internal/db`
  (package `db`), against `sql_package: "database/sql"`. sqlc validates
  queries against the schema at generate time, so typos fail at
  generation, not runtime. Workflow: migration → queries →
  `sqlc generate` → compiler errors point at every stale call site.
  No `gen/` marker dir: one generator, output identified by its
  `// Code generated ... DO NOT EDIT` header. Revisit if a second
  generator appears.
- **Layering**: `internal/db` is mechanism-only (generated, never
  hand-edited). Multi-statement domain operations — e.g. FinishSnippet =
  insert sitting + set `finish_sitting_id`, via `q.WithTx(tx)` — live in
  `internal/worklog`, the domain-rules layer. `main.go` talks to
  `worklog`; only `worklog` talks to `db`.
- **No ORM** — 3 tables, sqlc-generated accessors plus hand-written domain
  operations. The store layer is the portability seam if the database ever
  changes (unlikely; SQLite *is* the deployment story: single binary +
  data volume).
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
