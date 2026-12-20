package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"snip/internal/db"
)

// op is a mutation the store can apply to a snippet. Each snippet write
// names exactly one op so the freeze matrix (invariants.md §5) can be
// checked against the snippet's state before the write happens.
type op string

const (
	opRename     op = "rename"
	opPin        op = "pin"
	opDue        op = "due"
	opBoardMove  op = "board-move"
	opParentMove op = "parent-move"
	opArchive    op = "archive"
	opUnarchive  op = "unarchive"
	opFinish     op = "finish"
	opUnfinish   op = "unfinish"
	opNewSitting op = "new-sitting"
)

// allowed reports whether op o may run against snippet snip, per the
// freeze matrix (transcribed from invariants.md §5). archive/unarchive are
// pure bit-toggles (direction only); everything else is subject to the
// archived dominance barrier, then the finished-freeze.
//
// The matrix governs *changes*: a redundant op (target value already holds)
// is caught by the door's unchanged check before the matrix is ever
// consulted, so allowed never sees one — this stays literally the §5 table.
//
// Freeze matrix:
//
//	|             | rename | pin | due date | board move | parent move | archive/unarchive | finish/unfinish | new sitting |
//	|-------------|--------|-----|----------|------------|-------------|-------------------|-----------------|-------------|
//	| active      | ✓      | ✓   | ✓        | ✓          | ✓           | ✓ (archive)       | ✓               | ✓           |
//	| finished    | ✗      | ✗   | ✗        | ✓          | ✗           | ✓ (archive)       | unfinish only   | ✗           |
//	| archived    | ✗      | ✗   | ✗        | ✗          | ✗           | ✓ (unarchive ONLY)| ✗               | ✗           |
//
// archived dominates: while a snippet is archived, unarchive is the only
// legal op. finished freezes rename/pin/due/parent-move/new-sitting,
// but board-move (filing) and archive stay legal, and finish gives way to
// unfinish as the only completion direction.
func allowed(snip db.Snippet, o op) bool {
	archived := snip.Archived != 0
	finished := snip.FinishSittingID.Valid

	// Strictest first: archive/unarchive toggles, then archived dominance,
	// then the finished-freeze; active (the bottom rung) has no rules.

	// archive: only if not already archived
	if o == opArchive {
		return !archived
	}
	// unarchive: only if currently archived
	if o == opUnarchive {
		return archived
	}

	// archived dominates: every remaining op is frozen (unarchive already
	// returned above).
	if archived {
		return false
	}

	// Past the archived barrier: this snippet is active or finished.

	// on finished, only board-move (filing) and unfinish remain legal
	if finished {
		return o == opBoardMove || o == opUnfinish
	}

	// active: everything allowed
	return true
}

// guard checks op o against snip's state, and if allowed runs action.
// If not allowed it returns a descriptive error so callers can tell the
// user why the op was refused.
func guard(snip db.Snippet, o op, action func() error) error {
	if !allowed(snip, o) { // Check if the action is illegal
		return fmt.Errorf("%s: %w (archived=%v, finished=%v)",
			o, ErrFrozen, snip.Archived != 0, snip.FinishSittingID.Valid)
	}
	return action() // run the actual function if it's not illegal
	// values returned pass through closure, guard only return error
}

// validateFinishSitting checks the sitting a finish points at is real and
// belongs to the snippet being finished. This is NOT part of the §5 freeze
// matrix (that is snippet-state × op); it is op-specific argument
// validation for the finish op — the FK only guarantees the sitting row
// exists, not that it belongs to this snippet.
func validateFinishSitting(ctx context.Context, q *db.Queries, snippetID, sittingID int64) error {
	sitting, err := q.GetSitting(ctx, sittingID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("finish: sitting %d: %w", sittingID, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("finish: load sitting %d: %w", sittingID, err)
	}
	if sitting.SnippetID != snippetID {
		return fmt.Errorf("finish: sitting %d belongs to snippet %d, not %d: %w",
			sittingID, sitting.SnippetID, snippetID, ErrSittingMismatch)
	}
	return nil
}

// validateParentMove ensures reparenting does not create a cycle: if the new
// parent is (or is an ancestor of) the snippet being moved, walking up the
// parent chain from that parent would reach the snippet itself. A nil parent
// (move to root) is always safe, as is a self-parent (FK rejects that anyway,
// but we refuse it with a clear error first).
func validateParentMove(ctx context.Context, q *db.Queries, snippetID int64, parentID sql.NullInt64) error {
	if !parentID.Valid {
		return nil // moving to root: impossible to create a cycle
	}
	if parentID.Int64 == snippetID {
		return fmt.Errorf("set snippet parent: %w", ErrWouldCreateCycle)
	}

	// Walk up from the new parent; reaching snippetID means it is a descendant
	// of the proposed parent -> cycle.
	anchor := parentID.Int64
	for {
		parent, err := q.GetSnippet(ctx, anchor)
		if err != nil {
			return fmt.Errorf("set snippet parent: load snippet %d: %w", anchor, err)
		}

		if !parent.ParentID.Valid {
			return nil // reached a root: no cycle
		}

		// keep looping up
		anchor = parent.ParentID.Int64
		if anchor == snippetID {
			return fmt.Errorf("set snippet parent: %w", ErrWouldCreateCycle)
		}
	}
}
