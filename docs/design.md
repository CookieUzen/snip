# Snip — design notes

*The why. Vocabulary and philosophy only — mechanics live in the sibling docs
(schema.md, invariants.md, stack.md, store.md). Last updated: schema v1 +
create-idempotency filed under Deferred.*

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

## Doc map

- `schema.md` — tables, types, SQL gotchas, query conventions
- `invariants.md` — the rules that must never break (incl. the freeze matrix)
- `stack.md` — technology choices and layout, with reasons
- `store.md` — the store layer's mechanics and handoff state

## Deferred / open questions

- Freeze matrix (invariant 5) — designed; enforcement is being built in
  the store layer (see store.md build order).
- Delete policy (invariant 7) — settled as archive-only; before the API.
- Multi-user = user_id column + scoping (only if ever needed).
- Create idempotency (idempotency keys) — after the store's no-op door,
  create is the **only non-idempotent operation** left: a lost create
  response retried mints a duplicate snippet (there is no "already holds"
  to compare; every other op is idempotent via the `unchanged` predicates).
  Fix: a client-supplied token per create-*intent*, checked in-tx before
  insert — key found → return the existing row, no bump; key new → insert
  with it, bump, commit. Preferred shape: a separate
  `idempotency_keys(key TEXT PRIMARY KEY, snippet_id REFERENCES snippet,
  created_at)` table, NOT a `client_key` column on snippet — GC then
  deletes stale tokens without touching snippets (GC horizon must exceed
  the worst-case retry window; after GC a late retry makes a benign
  duplicate, fine under archive-only deletes). Client-minted primary keys
  rejected: breaks "store owns ids" and turns id into client trust.
  Settle + build when the API layer lands.
- The client: SvelteKit PWA, three-page UI (Today / pile / Summary),
  task widget with swipe gestures, quick-add input. Designed when the
  backend is done.
