# Snip — key invariants

*The rules that must never break. This is the single source of truth for
rule semantics; code that mirrors them (e.g. the store's `freeze.go`)
is a transcription of THIS file, not the other way round.
Last updated: schema v1.*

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
   Mechanism: see store.md (`freeze.go` = this table as code; every
   snippet write goes through the guarded door, so bypass is structural,
   not remembered).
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
