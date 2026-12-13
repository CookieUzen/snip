# Store layer — design & handoff

*Where the store is, what it learned, and what's next. Companion to design.md —
vocabulary there is frozen here too. Last updated: after the guarded write door + first setters.*

## What exists (internal/store/store.go)

- **`Store`** — owns the connection (`conn *sql.DB`), the sqlc runner
  (`q *db.Queries`), and the clock (`now func() time.Time`, defaulted to
  `time.Now` — tests substitute a frozen clock here).
- **`Open`/`Close`** — `Open` delegates connection+migration to
  `internal/sqlitedb` and owns closing.
- **`write`** — the atomic write executor:
  `BeginTx → defer tx.Rollback (no-op after Commit) → q.WithTx(tx) →
  BumpLastWriteID → fn(q, lastWriteID) → Commit`.
  Every write method goes through it. It is the only place the bump
  exists; the only place a transaction is opened.
- **`CreateSnippet`** — the pattern-proof: db-native signature
  (`db.CreateSnippetParams` in, `db.Snippet` out), closure passed to
  `write`, store-owned fields (`LastWriteID`, `CreatedAt`) overridden
  inside the closure so callers cannot supply them.
- **`FormatTimestamp` / `FormatDate`** — pure converters.
  Timestamps: RFC3339 UTC. Dates: `2006-01-02` (Y-M-D). Date-only
  columns (pinned/due) are calendar dates; created_at is an instant.

## Invariants (and where they live)

| invariant | enforced at |
|---|---|
| every write bumps `last_write_id` | `write` — the only call site |
| bump + rows commit together (sync-safety: never a partially-consumed id) | `write` — bump is inside the tx |
| store owns `last_write_id` + `created_at` | overwritten inside the closure, callers cannot supply |
| timestamps UTC RFC3339 / dates Y-M-D | `FormatTimestamp` / `FormatDate` |
| errors wrap as they flow, log once at the top | `fmt.Errorf("...: %w", err)` per step |
| freeze matrix (invariants.md §5) | **planned: `freeze.go` + `writeSnippet` (see below)** |

Trust model: optimistic *inside* the store package (guards against
forgetting), structural *at the package edge* (lowercase API — no
caller can bypass the bump or the guards), floor = SQLite (FKs, STRICT).

## TODO — build order (each depends on the last)

1. **`GetSnippet`** — first read query. SQL in `queries/snippet.sql`,
   `sqlc generate`, thin wrapper. Reads do NOT bump.
   Needed by: everything below (guards read state inside the tx).
2. **`freeze.go`** — the matrix from invariants.md §5, as code:
   `op` enum (rename, repin, due, board-move, parent-move, archive,
   restore, finish, unfinish, new-sitting), `allowed(state, op)`,
   `guard(snip, op, action) error`.
   One transcription; archived → restore ONLY; board-move legal on
   finished; everything else active-only.
3. **`writeSnippet`** — guarded door:
   `s.write(ctx, func(q, id) { read state in-tx; guard(); fn(q, id, snip) })`.
   Snippet setters use this, never plain `write`.
4. **`FinishSnippet`** first (pattern-proof; refuses double-finish via
   the handed `snip`; FK enforces sitting existence), then the setters:
   - board move (archived gate only — legal on finished)
   - rename / repin / due / parent-move (finished-frozen)
   - `SetSnippetArchived` (true = archive; false = restore, the only
     op allowed on archived — reversed gate)
   - `UnfinishSnippet` — needs new SQL: `SET finish_sitting_id = NULL`
5. **`:memory:` test** — real migrations via `Open(":memory:")`, frozen
   clock, assert ID / LastWriteID / CreatedAt. Also settles WAL-pragma-
   on-memory-DB behavior empirically.

## Rules settled this session

- **Batching:** one op = one bump, or one logical op = one tx with one
  bump. Never bump-once without a tx (a reader mid-batch consumes the
  cursor partially → lost writes).
- **No nested transactions:** composites (e.g. `CreateFinishedSnippet`)
  must call the tx-bound `q` inside one `write` closure — never another
  public write method (it would try to open a nested tx).
- **db-native types for now** (`db.CreateSnippetParams` in/out);
  domain wrapper types are a deliberate later decision, triggered by
  handlers pattern-matching on `int64` bools or `.Valid` fields.
- **Nullable column setters take `sql.Null*`, never a bare `int64`/`string`.**
  `SetSnippetParent` / `SetSnippetBoard` take `sql.NullInt64` (nil = unset:
  move to root / boardless); `SetSnippetPinnedDate` / `SetSnippetDueDate`
  take `sql.NullString` (nil = clear). A bare `int64`/`string` cannot
  represent “clear”, so giving up `sql.Null*` would silently drop the
  ability to unset the field — settled *not* to do that.
- **Setters return `error` only.** The row comes back but nobody wants it.
- **`s` is the receiver — don't shadow it.** Query results get names
  like `row`/`snip`, never `s`.
- **Composite/computed pieces:** guard lives in the store, optimistic
  inside the package, structural at its edge. Rules stay next to the
  data they guard; UI layers may *hide* disabled actions but the store
  still refuses them.

## Glossary of the pattern (for future readers)

- closure does the snippet-specific part
- `writeSnippet` does the rules part
- `write` does the transaction part
- nobody hand-writes any of those parts again
