# Snip — docs

Everything the docs know, and where to look. **Read these as drafts:**
per AGENTS.md, all `.md` files here are mostly AI-written — verify
against the code when a claim matters, and fix the doc when the code wins.

| doc | what's in it | read when |
|---|---|---|
| [design.md](design.md) | core thesis, frozen vocabulary, doc map, open questions | always first — the *why* |
| [schema.md](schema.md) | tables, types, SQL gotchas, sync model, query conventions | writing SQL or touching migrations |
| [invariants.md](invariants.md) | the rules that must never break (incl. the freeze matrix) | store-layer work — the rule source of truth |
| [stack.md](stack.md) | technology choices, project layout, reasons | onboarding, "why is it this way" |
| [store.md](store.md) | store-layer design, invariants map, build order, settled rules | working on `internal/store` |

Reading order for a newcomer: design → stack → schema → invariants → store.

## Conventions for these docs

- **Each doc has a "last updated" line** — update it when the doc changes.
- **`invariants.md` is the single source of truth** for rule semantics.
  Code that enforces rules (e.g. the store's `freeze.go`, when it exists)
  is a *transcription* of that doc — doc → code, never code → doc.
- **The code wins.** Where any doc contradicts the code, the code is
  right and the doc gets fixed in the same commit.
- Vocabulary is frozen in design.md's table; these docs use those words
  (snippet, board, sitting, finish, pinned, archived) exactly as the
  schema does.
