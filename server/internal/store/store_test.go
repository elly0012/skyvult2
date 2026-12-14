package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBackupIsAWorkingCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO investor_leads (id, name, email, message, at) VALUES ('l1', 'Ama', 'ama@example.com', 'hi', 1)`); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "copy.db")
	if err := st.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if err := st.Backup(ctx, dest); err == nil {
		t.Fatal("overwrote an existing backup")
	}
	cp, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	var name string
	if err := cp.DB.QueryRowContext(ctx, `SELECT name FROM investor_leads WHERE id = 'l1'`).Scan(&name); err != nil || name != "Ama" {
		t.Fatalf("copy is missing data: %q %v", name, err)
	}
}
