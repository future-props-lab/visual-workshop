package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type visualOriginalSDK struct {
	metadata protocol.SourceOriginal
	data     []byte
	copies   int
}

func (s *visualOriginalSDK) SourceOriginal(ctx context.Context, session, id string, limit int64) (protocol.SourceOriginal, error) {
	if session != "synthetic-session" || id != s.metadata.AssetID || limit < s.metadata.ByteSize {
		return protocol.SourceOriginal{}, errors.New("unexpected original scope")
	}
	return s.metadata, ctx.Err()
}

func (s *visualOriginalSDK) CopySourceOriginal(ctx context.Context, session string, expected protocol.SourceOriginal, limit int64, w io.Writer) error {
	if session != "synthetic-session" || expected != s.metadata || limit < expected.ByteSize {
		return errors.New("unexpected original copy")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.copies++
	_, err := w.Write(s.data)
	return err
}

func TestSourceOriginalVisualReceiptAndCachedRead(t *testing.T) {
	ctx := context.Background()
	_, files, db := fixtureAssets(t)
	bindings := NewSourceOriginalBindings(db)
	input := sourceOriginalInputIDs("e26a9842-ab52-4ced-b101-de1530204f00")
	data := bytes.Repeat([]byte("data"), 32)
	input.Items[0].Binding.SHA256 = digest(string(data))
	b := input.Items[0].Binding
	result, err := bindings.ImportSourceOriginals(ctx, input, sourceOriginalChecks(db))
	if err != nil || len(result.ReceiptIDs) != 1 {
		t.Fatal(result, err)
	}
	// This synthetic receipt was written by Visual's original v1 implementation.
	// Its namespace and byte-exact encoding must survive resolver changes.
	var fingerprint string
	if err := db.QueryRowContext(ctx, "SELECT fingerprint FROM asset_upload_receipts WHERE id=?", result.ReceiptIDs[0]).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	if result.ReceiptIDs[0] != "f36fd7e0-da9d-53a7-ab7c-006bbcac3f1d" || fingerprint != "9c621d34f5b247b77e1ec74ca5d4b25dd3dc55190fb4121c26dadc042a04e962" {
		t.Fatal("visual-source-original-binding-v1 receipt changed", result.ReceiptIDs[0], fingerprint)
	}

	cache, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(cache, 0700); err != nil {
		t.Fatal(err)
	}
	sdk := &visualOriginalSDK{data: data, metadata: protocol.SourceOriginal{
		Schema: 1, AssetID: b.AssetID, ApplicationID: b.Application, Filename: b.Filename,
		MIME: b.MIME, ByteSize: b.ByteSize, SHA256: b.SHA256,
		ResourceKind: protocol.SourceOriginalKind, Mode: "historical",
	}}
	var denied error
	resolver, err := sourceassets.New(sourceassets.Config{
		Bindings: bindings, Core: sdk, CacheRoot: cache, MaxBytes: 1024,
		Subject: func(context.Context) (sourceassets.Subject, error) {
			return sourceassets.Subject{
				AccountID: "synthetic-account", LegacyOwner: b.Owner, Application: "dsh-visual-workshop",
				UserSession: "synthetic-session", Fresh: func(context.Context) error { return denied },
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	files, err = files.WithImportedOriginals(resolver)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		file, _, err := files.Content(ctx, b.Owner, b.AssetID)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(file)
		file.Close()
		if err != nil || !bytes.Equal(raw, data) {
			t.Fatal("original bytes changed", err)
		}
	}
	if sdk.copies != 1 {
		t.Fatal("cache miss on second read")
	}
	denied = errors.New("access revoked")
	if file, _, err := files.Content(ctx, b.Owner, b.AssetID); file != nil || !errors.Is(err, denied) {
		t.Fatal("cached bytes bypassed authorization", err)
	}
	denied = nil
	if _, err := db.ExecContext(ctx, "UPDATE asset_upload_receipts SET fingerprint='changed' WHERE id=?", result.ReceiptIDs[0]); err != nil {
		t.Fatal(err)
	}
	var conflict *fault.Error
	if file, _, err := files.Content(ctx, b.Owner, b.AssetID); file != nil || !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Code != "source_original_binding_conflict" {
		t.Fatal("cached bytes bypassed visual receipt validation", err)
	}
}

func TestSourceOriginalVisualRejectsOtherCoreApplications(t *testing.T) {
	_, _, db := fixtureAssets(t)
	store := NewSourceOriginalBindings(db)
	input := sourceOriginalInput(1)
	input.Items[0].Binding.Application = "dsh-video-editor"
	if _, err := store.ImportSourceOriginals(t.Context(), input, sourceOriginalChecks(db)); err == nil {
		t.Fatal("a valid Core application is not sufficient for a Visual receipt")
	}
	if _, err := store.LookupSourceOriginal(t.Context(), input.Items[0].Binding.Owner, input.Items[0].Binding.AssetID); err == nil {
		t.Fatal("foreign import wrote a readable receipt")
	}
}
