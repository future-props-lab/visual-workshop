package storage

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
)

func insertCleanup(t *testing.T, s *Projects, owner, id, refs string) {
	t.Helper()
	_, e := s.db.Exec(`INSERT INTO visual_card_cleanups(owner_user_id,request_id,fingerprint,deleted_card_ids,changed_cards,detached_documents,reference_request_ids) VALUES(?,?,'retained','["old-card"]','[]','[]',?)`, owner, id, refs)
	if e != nil {
		t.Fatal(e)
	}
}
func insertCleanupFile(t *testing.T, s *Projects, owner, id, asset, state string) {
	t.Helper()
	_, e := s.db.Exec(`INSERT INTO visual_card_cleanup_files(owner_user_id,request_id,asset_id,revision,status,data) VALUES(?,?,?,3,?,'{"title":"旧原件","byte_size":7,"media_kind":"image","reason":""}')`, owner, id, asset, state)
	if e != nil {
		t.Fatal(e)
	}
}

type cleanupFiles struct {
	calls  int
	fail   bool
	after  func()
	status string
}

func (f *cleanupFiles) RemoveVisualCardFile(_ context.Context, _ string, id string, rev int64, _ func(context.Context) error) (assets.VisualCleanupFile, error) {
	f.calls++
	if f.after != nil {
		f.after()
	}
	if f.fail {
		return assets.VisualCleanupFile{}, errors.New("unknown")
	}
	status := f.status
	if status == "" {
		status = "deleted"
	}
	return assets.VisualCleanupFile{ID: id, Revision: rev, Title: "旧原件", Kind: "image", ByteSize: 7, Status: status}, nil
}

type cleanupReferences struct {
	db   *sql.DB
	fail bool
}

func (f cleanupReferences) Deliver(ctx context.Context, owner, id string) error {
	if f.fail {
		return errors.New("unconfirmed")
	}
	_, e := f.db.ExecContext(ctx, `UPDATE visual_canvas_reference_mutations SET state='delivered' WHERE owner_user_id=? AND request_id=?`, owner, id)
	return e
}
func TestCardCleanupReadsKeepOwnerStatusAndMissingReferenceReceipts(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	insertCleanup(t, s, "owner", "request", `["unknown","unknown"]`)
	insertCleanupFile(t, s, "owner", "request", "old-file", "pending")
	insertCleanup(t, s, "foreign", "private", `[]`)
	c := &CardCleanups{Projects: s}
	pending, e := c.Pending(ctx, "owner")
	if e != nil || len(pending) != 1 || pending[0].References != 1 || pending[0].Files != 1 {
		t.Fatal(pending, e)
	}
	status, e := c.Status(ctx, "owner", "request")
	if e != nil || status.Files[0].Title != "旧原件" || status.PendingReferences != 1 {
		t.Fatal(status, e)
	}
	if _, e = c.Status(ctx, "foreign", "request"); e == nil {
		t.Fatal("foreign receipt exposed")
	}
	status, e = c.Retry(ctx, "owner", "request", projectFresh)
	if e != nil || status.PendingReferences != 1 || status.Files[0].Status != "pending" {
		t.Fatal("unknown reference acknowledged", status, e)
	}
	var fingerprint string
	if e = s.db.QueryRow(`SELECT fingerprint FROM visual_card_cleanups WHERE request_id='request'`).Scan(&fingerprint); e != nil || fingerprint != "retained" {
		t.Fatal("read rewrote receipt", e)
	}
}
func TestCardCleanupRetriesPreserveUnknownAndSerializeTerminalDecisions(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	insertCleanup(t, s, "owner", "request", `[]`)
	insertCleanupFile(t, s, "owner", "request", "old-file", "pending")
	f := &cleanupFiles{fail: true}
	c := &CardCleanups{Projects: s, Files: f}
	result, e := c.Retry(ctx, "owner", "request", projectFresh)
	if e != nil || result.Files[0].Status != "pending" {
		t.Fatal("unknown file result acknowledged", result, e)
	}
	f.fail = false
	var group sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		group.Go(func() { _, e := c.Retry(ctx, "owner", "request", projectFresh); errs <- e })
	}
	group.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if f.calls != 2 {
		t.Fatal("concurrent retry repeated removal", f.calls)
	}
	p, e := c.Pending(ctx, "owner")
	if e != nil || len(p) != 0 {
		t.Fatal(p, e)
	}
	result, e = c.Status(ctx, "owner", "request")
	if e != nil || result.Files[0].Status != "deleted" || result.Files[0].Revision != 3 {
		t.Fatal(result, e)
	}
}
func TestCardCleanupMalformedReceiptAndLateRevocationRetainPending(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	insertCleanup(t, s, "owner", "request", `[]`)
	insertCleanupFile(t, s, "owner", "request", "old-file", "pending")
	f := &cleanupFiles{}
	c := &CardCleanups{Projects: s, Files: f}
	revoked := false
	f.after = func() { revoked = true }
	fresh := func(context.Context) error {
		if revoked {
			return errors.New("revoked")
		}
		return nil
	}
	if _, e := c.Retry(ctx, "owner", "request", fresh); e == nil {
		t.Fatal("late revocation acknowledged")
	}
	result, e := c.Status(ctx, "owner", "request")
	if e != nil || result.Files[0].Status != "pending" {
		t.Fatal("unconfirmed result released reservation", result, e)
	}
	if _, e = s.db.Exec(`UPDATE visual_card_cleanup_files SET data='null'`); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Pending(ctx, "owner"); e == nil {
		t.Fatal("corrupt queue appeared empty")
	}
}

func TestCardCleanupLegacyUnpreviewedFileRemainsSkipped(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	insertCleanup(t, s, "owner", "old", `[]`)
	insertCleanupFile(t, s, "owner", "old", "unpreviewed", "skipped")
	if _, e := s.db.Exec(`UPDATE visual_card_cleanup_files SET revision=-1`); e != nil {
		t.Fatal(e)
	}
	f := &cleanupFiles{}
	c := &CardCleanups{Projects: s, Files: f}
	out, e := c.Retry(ctx, "owner", "old", projectFresh)
	if e != nil || out.Files[0].Revision != -1 || out.Files[0].Status != "skipped" || f.calls != 0 {
		t.Fatal("legacy retain evidence reinterpreted", out, e, f.calls)
	}
}

func TestCardCleanupActualAssetJournalReconcilesAfterBusinessAckRollback(t *testing.T) {
	s, files, filesDB := fixtureAssets(t)
	ctx := context.Background()
	uploaded, e := files.UploadLibrary(ctx, "owner", assets.Upload{RequestID: "cleanup-original", Filename: "keep.txt", MIME: "text/plain", Data: []byte("keep original"), MaxBytes: 1024})
	if e != nil {
		t.Fatal(e)
	}
	insertCleanup(t, s, "owner", "recover", `[]`)
	insertCleanupFile(t, s, "owner", "recover", uploaded.ID, "pending")
	if _, e = s.db.Exec(`UPDATE visual_card_cleanup_files SET revision=0`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec(`CREATE TRIGGER reject_cleanup_ack BEFORE UPDATE ON visual_card_cleanup_files BEGIN SELECT RAISE(ABORT,'lost ack');END`); e != nil {
		t.Fatal(e)
	}
	c := &CardCleanups{Projects: s, Files: files}
	if _, e = c.Retry(ctx, "owner", "recover", projectFresh); e == nil {
		t.Fatal("business acknowledgement failure concealed")
	}
	var state string
	if e = s.db.QueryRow(`SELECT status FROM visual_card_cleanup_files`).Scan(&state); e != nil || state != "pending" {
		t.Fatal("pending reservation released", state, e)
	}
	var scheduled int
	if e = filesDB.QueryRow(`SELECT count(*) FROM asset_file_deletions`).Scan(&scheduled); e != nil || scheduled != 1 {
		t.Fatal(scheduled, e)
	}
	if _, e = s.db.Exec(`DROP TRIGGER reject_cleanup_ack`); e != nil {
		t.Fatal(e)
	}
	restarted := &CardCleanups{Projects: s, Files: files}
	out, e := restarted.Retry(ctx, "owner", "recover", projectFresh)
	if e != nil || out.Files[0].Status != "deleted" {
		t.Fatal(out, e)
	}
	if e = filesDB.QueryRow(`SELECT count(*) FROM asset_file_deletions`).Scan(&scheduled); e != nil || scheduled != 1 {
		t.Fatal("recovery repeated original deletion", scheduled, e)
	}
	if n, e := files.CleanupOnce(ctx, 10); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
