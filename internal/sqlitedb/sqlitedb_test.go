package sqlitedb

import (
	"path/filepath"
	"testing"
)

// Just a basic test to make sure the code can open and migrate an empty db
func TestOpenMigrateBasic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	db, err := ConnectDB(path)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}

	if _, err := db.Query(`SELECT name FROM snippet`); err != nil {
		t.Errorf("snippet table query: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("close after first open: %v", err)
	}

	// Test second open

	db, err = ConnectDB(path)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("close after second open: %v", err)
	}
}
