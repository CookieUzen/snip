# Store layer — design & handoff

*Where the store is, what it learned, and what's next. Companion to design.md —
vocabulary there is frozen here too. Last updated: after the idempotent no-op
door — with the bump moved after the check-and-guard, so a no-op never touches
the cursor (no sentinel, no rollback-as-success).*

## What exists (internal/store/store.go)

- **`Store`** — owns the connection (`conn *sql.DB`), the sqlc runner
  (`q *db.Queries`), and the clock (`now func() time.Time`, defaulted to
  `time.Now` — tests substitute a frozen clock here).
- **`Open`/`Close`** — `Open` delegates connection+migration to
  `internal/sqlitedb` and owns closing.
- **`write`** — the atomic write executor:
  `BeginTx → defer tx.Rollback (no-op after Commit) → q.WithTx(tx) →
  fn(q) → Commit`. It is *just* the transaction part — it does not bump.
  Every write method goes through it. It is the only place a transaction
  is opened.
- **`BumpLastWriteID` call sites — exactly two**, both deliberate:
  inside `writeSnippet`'s `run` (only after the unchanged check and the
  guard pass), and inside `CreateSnippet`'s closure. Nothing else bumps.
  A no-op therefore commits nothing — its tx contains only the read.
- **`CreateSnippet`** — the pattern-proof: db-native signature
  (`db.CreateSnippetParams` in, `db.Snippet` out), closure passed to
  `write`, bumps inside the closure, store-owned fields (`LastWriteID`,
  `CreatedAt`) overridden there so callers cannot supply them.
- **`FormatTimestamp` / `FormatDate`** — pure converters.
  Timestamps: RFC3339 UTC. Dates: `2006-01-02` (Y-M-D). Date-only
  columns (pinned/due) are calendar dates; created_at is an instant.
- **`writeSnippet`** — the guarded door: `s.write(ctx, func (q) {
  GetSnippet in-tx; unchanged(snip) → out = snip, return nil (no bump);
  guard(snip, op, run) where run bumps then calls action(q, id) })`.
  The unchanged check runs before the guard — a no-op violates nothing —
  and before the bump — a no-op moves no cursor. Returns the row: the
  action fills it on a real write, the door fills it on a no-op. Every
  snippet setter uses this, never plain `write`.
- **`freeze.go`** — `op` enum, `allowed` (the §5 matrix as code), `guard`;
  plus the cross-row validators `validateFinishSitting` /
  `validateParentMove` that enforce invariants beyond the matrix.
- **`errors.go`** — sentinel taxonomy: `ErrFrozen`, `ErrNotFound`,
  `ErrSittingMismatch`, `ErrWouldCreateCycle`, `ErrInvalidDate`. Handlers
  classify 4xx via `errors.Is`; any other error is treated as 500.
- **Setters** — Finish / Unfinish / Archive / Unarchive / Name / Pin / Due /
  Board / Parent, all `(db.Snippet, error)`, each through `writeSnippet`,
  errors wrapped with operation context. Each supplies an `unchanged`
  predicate (what "already holds" means for that op) — setters are
  idempotent, see "Idempotent setters" below.
- **`normalizeDate`** — validates + canonicalizes date-only values to
  `YYYY-MM-DD` (wraps `ErrInvalidDate`).

## Invariants (and where they live)

| invariant | enforced at |
|---|---|
| every *real* change bumps `last_write_id` | bump runs only after the no-op check and the guard pass — `writeSnippet`'s `run` and `CreateSnippet`'s closure, the only call sites |
| bump + rows commit together (sync-safety: never a partially-consumed id) | bump is inside the same tx as the rows it stamps |
| store owns `last_write_id` + `created_at` | overwritten inside the closure, callers cannot supply |
| timestamps UTC RFC3339 / dates Y-M-D | `FormatTimestamp` / `FormatDate` |
| errors wrap as they flow, log once at the top | `fmt.Errorf("...: %w", err)` per step |
| freeze matrix (invariants.md §5) | `freeze.go` `allowed`/`guard`, reached via `writeSnippet` |
| a redundant write commits nothing (no phantom delta) | bump-after-check: a no-op never reaches the bump — nothing to unwind |
| the matrix governs *changes* — no-ops never reach it | `writeSnippet`: `unchanged` predicate runs before `guard` |

Trust model: optimistic *inside* the store package (guards against
forgetting), structural *at the package edge* (lowercase API — no
caller can bypass the bump or the guards), floor = SQLite (FKs, STRICT).

**Portability note.** The door's shape — load in-tx → compare → guard →
write — is the `SELECT ... FOR UPDATE` pattern on Postgres/MySQL. SQLite
has no `FOR UPDATE` (no row locks at all; one writer per database); its
equivalent lock is `BEGIN IMMEDIATE`, wired as DSN `_txlock=immediate`
in `internal/sqlitedb`. The invariant is portable ("a decision-read
shares the tx and the lock with its write"); the mechanism lives in one
package. Earlier the bump-first UPDATE accidentally did the lock-acquisition
job ("BEGIN IMMEDIATE in a costume") — the lock is now explicit, so moving
off SQLite means adding `FOR UPDATE` to the door's read, not re-deriving
statement ordering.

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
   `s.write(ctx, func(q) { read state in-tx; unchanged → return;
   guard(); bump; action(q, id) })`. Snippet setters use this, never
   plain `write`.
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
- **Lock acquisition is explicit, not smuggled.** The bump is a data
  write (record a delta), not a lock. The write lock comes from the DSN
  (`?_txlock=immediate` in `internal/sqlitedb`) plus
  `PRAGMA busy_timeout`. Earlier designs bumped first to grab the lock
  as a side effect — settled against: two jobs, two mechanisms.
- **db-native types for now** (`db.CreateSnippetParams` in/out);
  domain wrapper types are a deliberate later decision, triggered by
  handlers pattern-matching on `int64` bools or `.Valid` fields.
- **Nullable column setters take `sql.Null*`, never a bare `int64`/`string`.**
  `SetSnippetParent` / `SetSnippetBoard` take `sql.NullInt64` (nil = unset:
  move to root / boardless); `SetSnippetPinnedDate` / `SetSnippetDueDate`
  take `sql.NullString` (nil = clear). A bare `int64`/`string` cannot
  represent “clear”, so giving up `sql.Null*` would silently drop the
  ability to unset the field — settled *not* to do that.
- **Setters return `db.Snippet, error`.** The row is returned (callers may
  inspect it); errors wrap with operation context. (Earlier design said
  “error only”; the code returns the row — docs updated to match.)
- **`s` is the receiver — don't shadow it.** Query results get names
  like `row`/`snip`, never `s`.
- **Composite/computed pieces:** guard lives in the store, optimistic
  inside the package, structural at its edge. Rules stay next to the
  data they guard; UI layers may *hide* disabled actions but the store
  still refuses them.

## Glossary of the pattern (for future readers)

- setter supplies the predicate (what "already holds") and the action
- `writeSnippet` does the no-op compare, the rules part, and the bump
- `write` does the transaction part
- nobody hand-writes any of those parts again

## Idempotent setters (settled + built)

Setting a value that already holds is a successful no-op, NOT an error.
Uniform across ALL snippet setters (name / board / pin / due / parent /
archive / unarchive / finish / unfinish).

**Why (multi-device sync).** A lost response + retry, or a stale change from
another device, must not hit a redundant write: a redundant write used to be
`ErrFrozen` (a spurious failure when the end-state already held — e.g. the
retry of a lost archive response) and still committed a bump — a phantom
delta every sync client must pull.

**The mechanism — bump-after-check, not per-setter sprinkling.** The bump is
deliberately NOT in `write` — it runs only where a real change has been
decided:

- each setter supplies an `unchanged(snip) bool` predicate (what "already
  holds" means for that op) plus its action;
- `writeSnippet` loads the snippet in-tx and checks the predicate FIRST:
  if it holds, the door returns the in-tx row directly — no guard, no
  bump, nothing committed but the read;
- otherwise the guard runs, and only when it passes does the door bump
  the cursor and call the action with the fresh cursor value. Callers
  get `(row, nil)` on real writes and no-ops alike.

**Decisions settled:**

1. **Compare before guard** — "no-op violates nothing." A redundant op
   succeeds even where the op would be frozen (renaming a finished snippet
   to its own name, archiving an archived snippet). Consequence: `allowed()`
   in freeze.go is UNCHANGED — the matrix governs *changes*; no-ops never
   reach it. `ErrFrozen` means an illegal *change* to this state.
2. **Finish is idempotent on exact match**: already finished with the same
   sitting → no-op; finished with a different sitting → falls through the
   guard → `ErrFrozen` (renaming the finishing sitting rewrites history,
   invariants.md §2).
3. **One path, no pre-read fast path.** A no-op pays BEGIN + SELECT +
   COMMIT (empty). A pre-read outside the tx would reopen a TOCTOU race
   (stale guard state, stale returned row): any read that gates a write
   must share the tx with that write. The write lock is explicit:
   `?_txlock=immediate` makes every `BeginTx` a `BEGIN IMMEDIATE`, so
   the lock is held across compare + guard + write and they are atomic
   against all other writers. (`SetMaxOpenConns(1)` serializes writers
   today; the DSN flag keeps that true if the count ever rises.)

Ordering notes: validators (`validateParentMove`, `validateFinishSitting`)
run only on real changes — they pass trivially on a no-op anyway.
`normalizeDate` still runs before the tx, so a malformed date on a redundant
call stays `ErrInvalidDate`.

**Still to build:** the `:memory:` test asserting an idempotent call leaves
`last_write_id` unchanged (doubles as the first store test — see build order
above).