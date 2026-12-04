package schema

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestHistoricalSchemasAndFailClosedStartup(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	for name := range Registries() {
		if db, err := Open(ctx, root, name); err == nil {
			db.Close()
			t.Fatal("missing schema silently initialized")
		}
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("startup created missing data")
		}
	}
	if err := Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	for name := range Registries() {
		db, err := Open(ctx, root, name)
		if err != nil {
			t.Fatal(name, err)
		}
		var integrity string
		if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
			db.Close()
			t.Fatal(name, "integrity", err)
		}
		rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			db.Close()
			t.Fatal(name, err)
		}
		if rows.Next() {
			rows.Close()
			db.Close()
			t.Fatal(name, "foreign key violation")
		}
		rows.Close()
		if _, err := db.ExecContext(ctx, "UPDATE _fpl_service_schema SET checksum='changed' WHERE position=0"); err != nil {
			db.Close()
			t.Fatal(err)
		}
		db.Close()
		if db, err := Open(ctx, root, name); err == nil {
			db.Close()
			t.Fatal(name, "altered legacy history accepted")
		}
	}
	if err := Initialize(ctx, root); err == nil {
		t.Fatal("existing data overwritten")
	}
	if db, err := Open(ctx, root, "unknown"); err == nil {
		db.Close()
		t.Fatal("unowned service accepted")
	}
}
