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

func (s *Store) CreateSnippet(ctx context.Context, params db.CreateSnippetParams) (db.Snippet, error) {
	tx, err := s.conn.BeginTx(ctx, nil) // guarantee atomic
	if err != nil {
		return db.Snippet{}, fmt.Errorf("create snippet: begin tx: %w", err)
	}
	defer tx.Rollback() // no-operation if failure

	q := s.q.WithTx(tx) // transaction query

	lastWriteID, err := q.BumpLastWriteID(ctx)
	if err != nil {
		return db.Snippet{}, fmt.Errorf("create snippet: bump last_write_id: %w", err)
	}

	params.LastWriteID = lastWriteID
	params.CreatedAt = FormatTimestamp(s.now())

	snippet, err := q.CreateSnippet(ctx, params)
	if err != nil {
		return db.Snippet{}, fmt.Errorf("create snippet: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return db.Snippet{}, fmt.Errorf("create snippet: commit: %w", err)
	}

	return snippet, nil
}
