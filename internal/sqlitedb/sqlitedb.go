package sqlitedb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"snip/migrations"
)

func ConnectDB(path string) (*sql.DB, error) {
	// _txlock=immediate: every BeginTx takes the SQLite write lock up front
	// (BEGIN IMMEDIATE) instead of the default deferred BEGIN, which only
	// grabs the lock at the first write statement. With deferred BEGIN, a
	// read-then-write transaction (like the store's guarded door) can hit a
	// stale-snapshot SQLITE_BUSY_SNAPSHOT if another writer commits in
	// between — unrecoverable within the tx. With IMMEDIATE, writers queue
	// on busy_timeout instead. SetMaxOpenConns(1) already serializes
	// writers today, so this flag is about making the lock explicit rather
	// than an accident of statement order — and about being ready if the
	// connection count ever rises. See docs/store.md ("Idempotent
	// setters", decision 3).
	dsn := path + "?_txlock=immediate"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}

	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;", // queue for the write lock, don't error
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}

	// Ping to fail fast instead of on the first query
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}

	// Currently serial writes
	db.SetMaxOpenConns(1)

	// Goose migration.
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.FS)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("goose provider: %w", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return db, nil
}
