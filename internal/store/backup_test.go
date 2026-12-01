package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupPreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	out, err := db.Backup(context.Background(), dir, 14)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(out)
	if err != nil || before.Size() == 0 {
		t.Fatalf("missing backup: %v", err)
	}
	if err := db.backupInto(context.Background(), dir, out); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate backup: %v", err)
	}
	after, err := os.Stat(out)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() {
		t.Fatalf("backup replaced: %v", err)
	}
}
