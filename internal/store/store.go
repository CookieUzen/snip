package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"snip/internal/db"
	"snip/internal/sqlitedb"
)

// Store owns the database connection and the sqlc query runner. All reads
// and writes go through its methods; a single Store can serve concurrent use.
type Store struct {
	conn *sql.DB
	q    *db.Queries
	now  func() time.Time
}

// Open connects to the SQLite database at path, applies migrations, and
// returns a Store ready for use. The caller owns the Store and must Close it.
func Open(path string) (*Store, error) {
	conn, err := sqlitedb.ConnectDB(path)
	if err != nil {
		return nil, fmt.Errorf("store.Open: failed to create *Store: %w", err)
	}

	return &Store{conn: conn, q: db.New(conn), now: time.Now}, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.conn.Close()
}

// FormatTimestamp renders t as an RFC3339 UTC timestamp, the column format
// for instants (e.g. created_at).
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// FormatDate renders t as a YYYY-MM-DD calendar date, the column format for
// date-only columns (pinned_date, due_date).
func FormatDate(t time.Time) string {
	return t.Format(dateLayout)
}

const dateLayout = "2006-01-02"

// normalizeDate validates d and rewrites it to the canonical YYYY-MM-DD form
// used by the date-only columns. A NullString with Valid=false (meaning
// "clear") passes through unchanged; a malformed or out-of-range date returns
// an error wrapping ErrInvalidDate.
func normalizeDate(d sql.NullString) (sql.NullString, error) {
	if !d.Valid {
		return d, nil
	}
	t, err := time.Parse(dateLayout, d.String)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("date %q: %w", d.String, ErrInvalidDate)
	}
	return sql.NullString{String: FormatDate(t), Valid: true}, nil
}

// write opens a transaction, runs fn with the tx-bound runner, then commits.
// Every write path goes through here so its statements commit atomically.
//
// write is deliberately JUST the transaction part — it does not bump
// last_write_id. The bump happens where the decision to write happens:
// writeSnippet bumps only after its no-op check and freeze guard pass,
// CreateSnippet bumps inside its own closure. A closure that finds nothing
// to do simply doesn't bump, so its commit contains nothing but the read.
func (s *Store) write(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.conn.BeginTx(ctx, nil) // guarantee atomic
	if err != nil {
		return fmt.Errorf("write: begin tx: %w", err)
	}

	defer tx.Rollback() // do nothing if transaction goes through, rollback if borked

	q := s.q.WithTx(tx) // create transaction query

	if err := fn(q); err != nil {
		return err // closures wrap their own errors
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("write: commit: %w", err)
	}

	return nil // all good!
}

// writeSnippet is the guarded door for snippet mutations: it opens a write tx,
// loads the snippet in-tx, and bumps + runs action only if the operation
// passes the freeze guard. Snippet setters call this instead of write
// directly.
//
// Idempotency: unchanged(snip) is checked FIRST — before the guard, and
// before the bump. If the target value already holds, nothing runs: the
// in-tx row is returned and the tx commits (empty) without ever moving the
// cursor. A no-op violates nothing, and a redundant op (e.g. the retry of
// a lost archive response) must not fail.
func (s *Store) writeSnippet(ctx context.Context, id int64, operation op, unchanged func(snip db.Snippet) bool, action func(q *db.Queries, lastWriteID int64) (db.Snippet, error)) (db.Snippet, error) {
	var out db.Snippet

	err := s.write(ctx, func(q *db.Queries) error {
		// Get the snippet to operate on
		snippet, err := q.GetSnippet(ctx, id)
		if err != nil {
			return fmt.Errorf("%s: load snippet %d: %w", operation, id, err)
		}

		// idempotency: the target value already holds — nothing to change,
		// nothing to bump
		if unchanged != nil && unchanged(snippet) {
			out = snippet
			return nil
		}

		// now we ask guard whether this is legal; guard runs run() only when
		// the operation is allowed
		run := func() error {
			// the bump lives HERE: only a decided, real change moves the cursor
			lastWriteID, err := q.BumpLastWriteID(ctx)
			if err != nil {
				return fmt.Errorf("%s: bump last_write_id: %w", operation, err)
			}

			out, err = action(q, lastWriteID)
			return err
		}

		return guard(snippet, operation, run) // chuck the error up the chain
	})
	if err != nil {
		return db.Snippet{}, err
	}

	return out, nil
}

// GetSnippet fetches a snippet by id. Returns an error wrapping
// sql.ErrNoRows if no snippet has that id.
func (s *Store) GetSnippet(ctx context.Context, id int64) (db.Snippet, error) {
	snip, err := s.q.GetSnippet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Snippet{}, fmt.Errorf("get snippet %d, %w", id, ErrNotFound)
	}
	if err != nil {
		return db.Snippet{}, fmt.Errorf("get snippet: %w", err)
	}

	return snip, nil
}

// CreateSnippet inserts a new snippet. The store owns last_write_id and
// created_at; caller-supplied values for those fields are overwritten.
func (s *Store) CreateSnippet(ctx context.Context, params db.CreateSnippetParams) (db.Snippet, error) {
	var snippet db.Snippet

	createSnippetTX := func(q *db.Queries) error {
		// the store owns last_write_id: bump inside the tx so the cursor and
		// the new row commit together
		lastWriteID, err := q.BumpLastWriteID(ctx)
		if err != nil {
			return fmt.Errorf("bump last_write_id: %w", err)
		}

		params.LastWriteID = lastWriteID
		params.CreatedAt = FormatTimestamp(s.now())

		snip, err := q.CreateSnippet(ctx, params)
		if err != nil {
			return fmt.Errorf("create snippet: %w", err)
		}
		snippet = snip
		return nil
	}

	if err := s.write(ctx, createSnippetTX); err != nil {
		return db.Snippet{}, err // already wrapped by write/createSnippetTX
	}

	return snippet, nil
}

// FinishSnippet marks a snippet finished by pointing finish_sitting_id at
// sittingID, which must belong to that snippet. Idempotent: finishing with
// the sitting already named is a no-op; a *different* sitting falls through
// the guard as ErrFrozen (renaming the finishing sitting would rewrite
// history — invariants.md §2).
func (s *Store) FinishSnippet(ctx context.Context, snippetID int64, sittingID int64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		if err := validateFinishSitting(ctx, q, snippetID, sittingID); err != nil {
			return db.Snippet{}, err
		}

		row, err := q.FinishSnippet(ctx, db.FinishSnippetParams{
			SittingID:   sql.NullInt64{Int64: sittingID, Valid: true},
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("finish snippet: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opFinish,
		func(snip db.Snippet) bool {
			return snip.FinishSittingID.Valid && snip.FinishSittingID.Int64 == sittingID
		},
		actionFn)
}

// UnfinishSnippet clears a snippet's finish_sitting_id. Idempotent: clearing
// an already-NULL finish pointer is a no-op.
func (s *Store) UnfinishSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.UnfinishSnippet(ctx, db.UnfinishSnippetParams{
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("unfinish snippet: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opUnfinish,
		func(snip db.Snippet) bool { return !snip.FinishSittingID.Valid }, // idempotent: already NULL
		actionFn)
}

// ArchiveSnippet flips a snippet into the archived state. Idempotent:
// archiving an already-archived snippet is a no-op — exactly the
// lost-response-retry case the no-op door exists for.
func (s *Store) ArchiveSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetArchived(ctx, db.SetSnippetArchivedParams{
			Archived:    1,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("archive snippet: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opArchive,
		func(snip db.Snippet) bool { return snip.Archived != 0 }, // idempotent: already archived
		actionFn)
}

// UnarchiveSnippet flips a snippet out of the archived state. Idempotent:
// unarchiving an already-active snippet is a no-op.
func (s *Store) UnarchiveSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetArchived(ctx, db.SetSnippetArchivedParams{
			Archived:    0,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("unarchive snippet: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opUnarchive,
		func(snip db.Snippet) bool { return snip.Archived == 0 }, // idempotent: already active
		actionFn)
}

// SetSnippetName renames a snippet. Idempotent: renaming to the name already
// held is a no-op — including on a finished snippet, where a *different* name
// would be ErrFrozen.
func (s *Store) SetSnippetName(ctx context.Context, snippetID int64, name string) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetName(ctx, db.SetSnippetNameParams{
			Name:        name,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("set snippet name: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opRename,
		func(snip db.Snippet) bool { return snip.Name == name }, // idempotent: same name
		actionFn)
}

// SetSnippetPinnedDate pins a snippet to a date. Pass pinnedDate as a Valid
// sql.NullString to set the pin, or an invalid one (zero value) to clear it.
// Idempotent: pinning to the date already held is a no-op (compared after
// normalizeDate, so 2025-1-2 and 2025-01-02 agree); a malformed date stays
// ErrInvalidDate even on a redundant call.
func (s *Store) SetSnippetPinnedDate(ctx context.Context, snippetID int64, pinnedDate sql.NullString) (db.Snippet, error) {
	// Sanity check the time and reformat
	normalizedDate, err := normalizeDate(pinnedDate)
	if err != nil {
		return db.Snippet{}, err
	}

	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetPinnedDate(ctx, db.SetSnippetPinnedDateParams{
			PinnedDate:  normalizedDate,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("set snippet pinned date: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opPin,
		func(snip db.Snippet) bool { return snip.PinnedDate == normalizedDate }, // compared after normalizeDate
		actionFn)
}

// SetSnippetDueDate sets a snippet's due date. Pass dueDate as a Valid
// sql.NullString to set it, or an invalid one (zero value) to clear it.
// Idempotent: setting the date already held is a no-op (compared after
// normalizeDate); a malformed date stays ErrInvalidDate even on a redundant call.
func (s *Store) SetSnippetDueDate(ctx context.Context, snippetID int64, dueDate sql.NullString) (db.Snippet, error) {
	// Sanity check the time and reformat
	normalizedDate, err := normalizeDate(dueDate)
	if err != nil {
		return db.Snippet{}, err
	}

	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetDueDate(ctx, db.SetSnippetDueDateParams{
			DueDate:     normalizedDate,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("set snippet due date: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opDue,
		func(snip db.Snippet) bool { return snip.DueDate == normalizedDate }, // compared after normalizeDate
		actionFn)
}

// SetSnippetBoard files a snippet onto a board. Pass boardID as a Valid
// sql.NullInt64 to set it, or an invalid one (zero value) to move the
// snippet boardless. Idempotent: filing onto the board already held is a
// no-op (board is legal even on finished snippets — same-board is a no-op there too).
func (s *Store) SetSnippetBoard(ctx context.Context, snippetID int64, boardID sql.NullInt64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		row, err := q.SetSnippetBoard(ctx, db.SetSnippetBoardParams{
			BoardID:     boardID,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("set snippet board: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opBoardMove,
		func(snip db.Snippet) bool { return snip.BoardID == boardID }, // idempotent: same board
		actionFn)
}

// SetSnippetParent re-parents a snippet in the tree. Pass parentID as a
// Valid sql.NullInt64 to set it, or an invalid one (zero value) to move
// the snippet to root level. Idempotent: re-parenting under the parent
// already held is a no-op — so the cycle validator only runs on real changes.
func (s *Store) SetSnippetParent(ctx context.Context, snippetID int64, parentID sql.NullInt64) (db.Snippet, error) {
	actionFn := func(q *db.Queries, lastWriteID int64) (db.Snippet, error) {
		if err := validateParentMove(ctx, q, snippetID, parentID); err != nil {
			return db.Snippet{}, err
		}

		row, err := q.SetSnippetParent(ctx, db.SetSnippetParentParams{
			ParentID:    parentID,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return db.Snippet{}, fmt.Errorf("set snippet parent: %w", err)
		}

		return row, nil
	}

	return s.writeSnippet(ctx, snippetID, opParentMove,
		func(snip db.Snippet) bool { return snip.ParentID == parentID }, // idempotent: same parent
		actionFn)
}