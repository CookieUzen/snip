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
