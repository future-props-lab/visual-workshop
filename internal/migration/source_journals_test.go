package migration

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestEmptyReadJournalsAreRetainedOnlyForExactUnchangedDatabase(t *testing.T) {
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	os.Chmod(base, 0700)
	database := filepath.Join(base, "service.db")
	body := []byte("exact original content")
	os.WriteFile(database, body, 0600)
	expected, e := fileHash(context.Background(), database)
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(database+"-wal", nil, 0600)
	os.WriteFile(database+"-shm", make([]byte, 32768), 0600)
	if e = settleEmptyTargetJournal(context.Background(), expected, base, func(context.Context) error { return nil }); e != nil {
		t.Fatal(e)
	}
	now, e := fileHash(context.Background(), database)
	if e != nil || now != expected {
		t.Fatal("database bytes changed")
	}
	backups, e := filepath.Glob(filepath.Join(base, ".source-read-journals-*"))
	if e != nil || len(backups) != 1 {
		t.Fatal("read journal evidence lost")
	}
	st, e := os.Stat(filepath.Join(backups[0], "retained-shm"))
	if e != nil || st.Size() != 32768 {
		t.Fatal("shared memory not retained")
	}
}
func TestNonemptyOrMismatchedJournalStateIsNeverMovedOrDiscarded(t *testing.T) {
	for _, changed := range []bool{false, true} {
		base, e := filepath.EvalSymlinks(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		os.Chmod(base, 0700)
		database := filepath.Join(base, "service.db")
		os.WriteFile(database, []byte("original"), 0600)
		expected, e := fileHash(context.Background(), database)
		if e != nil {
			t.Fatal(e)
		}
		if changed {
			os.WriteFile(database, []byte("modified"), 0600)
			os.WriteFile(database+"-wal", nil, 0600)
		} else {
			os.WriteFile(database+"-wal", []byte("uncheckpointed content"), 0600)
		}
		if settleEmptyTargetJournal(context.Background(), expected, base, func(context.Context) error { return nil }) == nil {
			t.Fatal("unsettled data accepted")
		}
		if _, e = os.Stat(database + "-wal"); e != nil {
			t.Fatal("unsettled journal discarded")
		}
	}
}
