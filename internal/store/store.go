package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
	"errors"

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

// write opens a transaction, bumps the last_write_id cursor, runs fn with the
// tx-bound runner and the fresh cursor value, then commits. Every write path
// goes through here so the bump and the changed rows commit atomically.
func (s *Store) write(ctx context.Context, fn func(q *db.Queries, lastWriteID int64) error) error {
	tx, err := s.conn.BeginTx(ctx, nil) // guarantee atomic
	if err != nil {
		return fmt.Errorf("write: begin tx: %w", err)
	}

	defer tx.Rollback() // do nothing if transaction goes through, rollback if borked

	q := s.q.WithTx(tx) // create transaction query

	lastWriteID, err := q.BumpLastWriteID(ctx)
	if err != nil {
		return fmt.Errorf("write: bump last_write_id: %w", err)
	}

	if err := fn(q, lastWriteID); err != nil {
		return err // closures wrap their own errors
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("write: commit: %w", err)
	}

	return nil // all good!
}

// writeSnippet is the guarded door for snippet mutations: it opens a write tx,
// loads the snippet in-tx, and runs action only if operation passes the freeze
// guard. Snippet setters call this instead of write directly.
func (s *Store) writeSnippet(ctx context.Context, id int64, operation op, action func(q *db.Queries, lastWriteID int64) error) error {
	runnerInTX := func(q *db.Queries, lastWriteID int64) error {
		// Get the snippet to operate on
		snippet, err := q.GetSnippet(ctx, id)
		if err != nil {
			return fmt.Errorf("%s: load snippet %d: %w", operation, id, err)
		}

		// Create the closure to run our action function
		fn := func() error {
			return action(q, lastWriteID) // give the action function what it needs
		}

		// now we ask guard if this is legal or not
		return guard(snippet, operation, fn) // chuck the error up the chain
	}

	return s.write(ctx, runnerInTX) // handoff to s.write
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

	createSnippetTX := func(q *db.Queries, lastWriteID int64) error {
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
// sittingID, which must belong to that snippet.
func (s *Store) FinishSnippet(ctx context.Context, snippetID int64, sittingID int64) (db.Snippet, error) {
	var finishedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		if err := validateFinishSitting(ctx, q, snippetID, sittingID); err != nil {
			return err
		}

		row, err := q.FinishSnippet(ctx, db.FinishSnippetParams{
			SittingID:   sql.NullInt64{Int64: sittingID, Valid: true},
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			finishedSnippet = db.Snippet{}
			return fmt.Errorf("finish snippet: %w", err)
		}

		finishedSnippet = row
		return nil
	}

	return finishedSnippet, s.writeSnippet(ctx, snippetID, opFinish, actionFn)
}

// UnfinishSnippet clears a snippet's finish_sitting_id
func (s *Store) UnfinishSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	var unfinishedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.UnfinishSnippet(ctx, db.UnfinishSnippetParams{
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("unfinish snippet: %w", err)
		}

		unfinishedSnippet = row
		return nil
	}

	return unfinishedSnippet, s.writeSnippet(ctx, snippetID, opUnfinish, actionFn)
}

// ArchiveSnippet flips a snippet into the archived state.
func (s *Store) ArchiveSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	var archivedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetArchived(ctx, db.SetSnippetArchivedParams{
			Archived:    1,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("archive snippet: %w", err)
		}

		archivedSnippet = row
		return nil
	}

	return archivedSnippet, s.writeSnippet(ctx, snippetID, opArchive, actionFn)
}

// UnarchiveSnippet flips a snippet out of the archived state.
func (s *Store) UnarchiveSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	var unarchivedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetArchived(ctx, db.SetSnippetArchivedParams{
			Archived:    0,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("unarchive snippet: %w", err)
		}

		unarchivedSnippet = row
		return nil
	}

	return unarchivedSnippet, s.writeSnippet(ctx, snippetID, opUnarchive, actionFn)
}

// SetSnippetName renames a snippet.
func (s *Store) SetSnippetName(ctx context.Context, snippetID int64, name string) (db.Snippet, error) {
	var renamedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetName(ctx, db.SetSnippetNameParams{
			Name:        name,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("set snippet name: %w", err)
		}

		renamedSnippet = row
		return nil
	}

	return renamedSnippet, s.writeSnippet(ctx, snippetID, opRename, actionFn)
}

// SetSnippetPinnedDate pins a snippet to a date. Pass pinnedDate as a Valid
// sql.NullString to set the pin, or an invalid one (zero value) to clear it.
func (s *Store) SetSnippetPinnedDate(ctx context.Context, snippetID int64, pinnedDate sql.NullString) (db.Snippet, error) {
	var pinnedSnippet db.Snippet

	// Sanity check the time and reformat
	normalizedDate, err := normalizeDate(pinnedDate)
	if err != nil {
		return db.Snippet{}, err
	}

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetPinnedDate(ctx, db.SetSnippetPinnedDateParams{
			PinnedDate:  normalizedDate,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("set snippet pinned date: %w", err)
		}

		pinnedSnippet = row
		return nil
	}

	return pinnedSnippet, s.writeSnippet(ctx, snippetID, opPin, actionFn)
}

// SetSnippetDueDate sets a snippet's due date. Pass dueDate as a Valid
// sql.NullString to set it, or an invalid one (zero value) to clear it.
func (s *Store) SetSnippetDueDate(ctx context.Context, snippetID int64, dueDate sql.NullString) (db.Snippet, error) {
	var dueSnippet db.Snippet

	// Sanity check the time and reformat
	normalizedDate, err := normalizeDate(dueDate)
	if err != nil {
		return db.Snippet{}, err
	}

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetDueDate(ctx, db.SetSnippetDueDateParams{
			DueDate:     normalizedDate,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("set snippet due date: %w", err)
		}

		dueSnippet = row
		return nil
	}

	return dueSnippet, s.writeSnippet(ctx, snippetID, opDue, actionFn)
}

// SetSnippetBoard files a snippet onto a board. Pass boardID as a Valid
// sql.NullInt64 to set it, or an invalid one (zero value) to move the
// snippet boardless.
func (s *Store) SetSnippetBoard(ctx context.Context, snippetID int64, boardID sql.NullInt64) (db.Snippet, error) {
	var boardSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.SetSnippetBoard(ctx, db.SetSnippetBoardParams{
			BoardID:     boardID,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("set snippet board: %w", err)
		}

		boardSnippet = row
		return nil
	}

	return boardSnippet, s.writeSnippet(ctx, snippetID, opBoardMove, actionFn)
}

// SetSnippetParent re-parents a snippet in the tree. Pass parentID as a
// Valid sql.NullInt64 to set it, or an invalid one (zero value) to move
// the snippet to root level.
func (s *Store) SetSnippetParent(ctx context.Context, snippetID int64, parentID sql.NullInt64) (db.Snippet, error) {
	var parentedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		if err := validateParentMove(ctx, q, snippetID, parentID); err != nil {
			return err
		}

		row, err := q.SetSnippetParent(ctx, db.SetSnippetParentParams{
			ParentID:    parentID,
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return fmt.Errorf("set snippet parent: %w", err)
		}

		parentedSnippet = row
		return nil
	}

	return parentedSnippet, s.writeSnippet(ctx, snippetID, opParentMove, actionFn)
}
