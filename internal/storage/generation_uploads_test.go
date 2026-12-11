package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

func uploadJournalInput() coregeneration.UploadInput {
	sum := sha256.Sum256([]byte("original"))
	return coregeneration.UploadInput{Owner: "owner", Project: "project", Application: coregeneration.ApplicationID, AssetID: "asset", Revision: 0, SHA256: hex.EncodeToString(sum[:]), Bytes: 8, Name: "原件.png", MIME: "image/png", Authorization: apphost.JobAuthorization{AccountID: "account", OwnerID: "owner", Role: "user", SessionID: "session"}}
}
func TestGenerationUploadJournalConcurrentAdmissionCASAndScopeSeparation(t *testing.T) {
	s := fixture(t)
	j, err := NewGenerationUploadJournal(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	input := uploadJournalInput()
	var wg sync.WaitGroup
	var winners atomic.Int32
	for range 8 {
		wg.Go(func() {
			_, created, err := j.Admit(ctx, input)
			if err != nil {
				t.Error(err)
			}
			if created {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatal("new admission count", winners.Load())
	}
	before, err := j.Read(ctx, input.Key())
	if err != nil {
		t.Fatal(err)
	}
	after := before
	after.Sequence++
	after.Phase = "beginning"
	if err = j.CompareAndSwap(ctx, before, after); err != nil {
		t.Fatal(err)
	}
	if err = j.CompareAndSwap(ctx, before, after); err == nil {
		t.Fatal("stale write acknowledged")
	}
	row, created, err := j.Admit(ctx, input)
	if err != nil || created || row.Sequence != 1 || row.Phase != "beginning" {
		t.Fatal("old receipt reacquired", created, err)
	}
	changed := input
	changed.Project = "other-linked-project"
	if _, created, err = j.Admit(ctx, changed); err != nil || !created {
		t.Fatal("current linked project scope collision", err)
	}
	changed = input
	changed.Authorization.SessionID = "other-session"
	if _, created, err = j.Admit(ctx, changed); err != nil || !created {
		t.Fatal("new original session scope collision", err)
	}
	var total int
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_native_generation_uploads`).Scan(&total); err != nil || total != 3 {
		t.Fatal(total, err)
	}
	if _, err = s.db.Exec(`UPDATE visual_native_generation_uploads SET value=value||' ' WHERE id=?`, input.Key()); err != nil {
		t.Fatal(err)
	}
	if _, err = j.Read(ctx, input.Key()); err == nil {
		t.Fatal("noncanonical or altered receipt accepted")
	}
}
func TestGenerationUploadJournalIgnoredWritesNeverAcknowledge(t *testing.T) {
	s := fixture(t)
	j, err := NewGenerationUploadJournal(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	input := uploadJournalInput()
	if _, err = s.db.Exec(`CREATE TRIGGER ignore_upload_admit BEFORE INSERT ON visual_native_generation_uploads BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := j.Admit(ctx, input); err == nil || created {
		t.Fatal("ignored insert minted admission")
	}
	if _, err = s.db.Exec(`DROP TRIGGER ignore_upload_admit`); err != nil {
		t.Fatal(err)
	}
	before, _, err := j.Admit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	after := before
	after.Sequence++
	after.Phase = "beginning"
	if _, err = s.db.Exec(`CREATE TRIGGER ignore_upload_transition BEFORE UPDATE ON visual_native_generation_uploads BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err = j.CompareAndSwap(ctx, before, after); err == nil {
		t.Fatal("ignored state issued acknowledgement")
	}
	got, err := j.Read(ctx, input.Key())
	if err != nil || got.Phase != "prepared" || got.Sequence != 0 {
		t.Fatal("ignored state changed", err)
	}
}

type uploadLostConnector struct {
	driver driver.Driver
	path   string
	lost   *atomic.Bool
}

func (c uploadLostConnector) Connect(context.Context) (driver.Conn, error) {
	raw, err := c.driver.Open(c.path)
	if err != nil {
		return nil, err
	}
	return uploadLostConn{Conn: raw, lost: c.lost}, nil
}
func (c uploadLostConnector) Driver() driver.Driver { return c.driver }

type uploadLostConn struct {
	driver.Conn
	lost *atomic.Bool
}

func (c uploadLostConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	return uploadLostTx{Tx: tx, lost: c.lost}, nil
}

type uploadLostTx struct {
	driver.Tx
	lost *atomic.Bool
}

func (t uploadLostTx) Commit() error {
	err := t.Tx.Commit()
	if err == nil && t.lost.Swap(false) {
		return errors.New("synthetic lost commit acknowledgement")
	}
	return err
}
func TestGenerationUploadJournalLostCommitRetainsRowWithoutNewPermitOnRestart(t *testing.T) {
	s := fixture(t)
	var sequence int
	var label, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&sequence, &label, &path); err != nil {
		t.Fatal(err)
	}
	lost := &atomic.Bool{}
	lost.Store(true)
	db := sql.OpenDB(uploadLostConnector{driver: s.db.Driver(), path: path, lost: lost})
	db.SetMaxOpenConns(1)
	defer db.Close()
	journal, err := NewGenerationUploadJournal(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	input := uploadJournalInput()
	_, created, err := journal.Admit(context.Background(), input)
	var unknown *sqlite.CommitError
	if !errors.As(err, &unknown) || created {
		t.Fatal("lost acknowledgement was reported as owned", created, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewGenerationUploadJournal(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	row, created, err := reopened.Admit(context.Background(), input)
	if err != nil || created || row.Phase != "prepared" {
		t.Fatal("restart minted old prepared receipt", created, err)
	}
}
