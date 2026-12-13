package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"snip/internal/db"
	"snip/internal/sqlitedb"
)

type Store struct {
	conn *sql.DB
	q    *db.Queries
	now  func() time.Time
}

// Opens a db using db backend
// Returns a store object to use with sqlc functions
func Open(path string) (*Store, error) {
	conn, err := sqlitedb.ConnectDB(path)
	if err != nil {
		return nil, fmt.Errorf("store.Open: failed to create *Store: %w", err)
	}

	return &Store{conn: conn, q: db.New(conn), now: time.Now}, nil
}

// Close the db connection
func (s *Store) Close() error {
	return s.conn.Close()
}

func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func FormatDate(t time.Time) string {
	return t.Format("2006-01-02")
}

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

// Fetches a snippet based on id
// returns sql.ErrNoRows if not found
func (s *Store) GetSnippet(ctx context.Context, id int64) (db.Snippet, error) {
	snip, err := s.q.GetSnippet(ctx, id)
	if err != nil {
		return db.Snippet{}, fmt.Errorf("get snippet: %w", err)
	}

	return snip, nil
}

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
			return err
		}

		finishedSnippet = row
		return nil
	}

	return finishedSnippet, s.writeSnippet(ctx, snippetID, opFinish, actionFn)
}

func (s *Store) UnfinishSnippet(ctx context.Context, snippetID int64) (db.Snippet, error) {
	var unfinishedSnippet db.Snippet

	actionFn := func(q *db.Queries, lastWriteID int64) error {
		row, err := q.UnfinishSnippet(ctx, db.UnfinishSnippetParams{
			LastWriteID: lastWriteID,
			ID:          snippetID,
		})
		if err != nil {
			return err
		}

		unfinishedSnippet = row
		return nil
	}

	return unfinishedSnippet, s.writeSnippet(ctx, snippetID, opUnfinish, actionFn)
}
