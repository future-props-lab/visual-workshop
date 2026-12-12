package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
	"github.com/google/uuid"
)

func sourceOriginalInput(n int) sourceassets.SourceOriginalImport {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	return sourceOriginalInputIDs(ids...)
}

func sourceOriginalInputIDs(ids ...string) sourceassets.SourceOriginalImport {
	in := sourceassets.SourceOriginalImport{Origin: sourceassets.SourceOriginalImportOrigin{ManifestSHA256: strings.Repeat("a", 64), ProviderReceiptSHA256: strings.Repeat("b", 64), TargetInstance: "synthetic-instance"}}
	for i, id := range ids {
		fp := digest(fmt.Sprintf("verified source asset %s", id))
		b := sourceassets.Binding{Schema: 1, Owner: "historical-owner", AssetID: id, Application: "dsh-visual-workshop", Locator: "source-" + fp, Filename: fmt.Sprintf("原件%d.png", i), Kind: "image", MIME: "image/png", ByteSize: 128, SHA256: strings.Repeat("d", 64), SourceFingerprint: fp}
		old := assets.Asset{ID: id, OwnerID: b.Owner, OriginalFilename: b.Filename, DisplayName: "Source 展示名", Kind: "image", MIMEType: "image/png", ByteSize: b.ByteSize, StorageVersion: 2, StorageKey: "actual-old-storage-key-" + id, Revision: 4, CreatedAt: "2026-01-01 00:00:00", UpdatedAt: "2026-01-02 00:00:00"}
		target := old
		target.StorageVersion = assets.ImportedStorageVersion
		target.StorageKey = b.Locator
		raw := []byte(fmt.Sprintf("{\n\"table\":\"visual_assets\",\"rowid\":%d,\"cells\":{\"id\":{\"type\":\"text\",\"value\":%q},\"unknown\":{\"type\":\"integer\",\"value\":\"9007199254740993\"}},\"sha256\":%q}\n", i, id, strings.Repeat("e", 64)))
		// This is deliberately not SHA(raw): Source's trusted RowID/Cells
		// canonical digest is independently verified by the external callback.
		in.Items = append(in.Items, sourceassets.SourceOriginalImportItem{SourceRow: raw, SourceAssetRowSHA256: strings.Repeat("e", 64), Original: sourceassets.SnapshotSourceOriginal(old), Projection: sourceassets.SnapshotSourceOriginal(target), Binding: b})
	}
	return in
}

func sourceOriginalChecks(db *sql.DB) sourceassets.SourceOriginalImportChecks {
	return sourceassets.SourceOriginalImportChecks{CheckStaging: func(ctx context.Context, origin sourceassets.SourceOriginalImportOrigin) error {
		if origin.TargetInstance != "synthetic-instance" {
			return errors.New("synthetic staging rejected")
		}
		var n int
		return db.QueryRowContext(ctx, `SELECT count(*) FROM asset_upload_receipts`).Scan(&n)
	}, VerifySource: func(ctx context.Context, origin sourceassets.SourceOriginalImportOrigin, item sourceassets.SourceOriginalImportItem) error {
		if !json.Valid(item.SourceRow) || item.SourceAssetRowSHA256 != strings.Repeat("e", 64) {
			return errors.New("synthetic source mismatch")
		}
		return ctx.Err()
	}}
}

func TestSourceOriginalBindingsAtomicImportExactSnapshotsAndMutableOrganization(t *testing.T) {
	_, _, db := fixtureAssets(t)
	store := NewSourceOriginalBindings(db)
	input := sourceOriginalInput(2)
	ctx := context.Background()
	result, err := store.ImportSourceOriginals(ctx, input, sourceOriginalChecks(db))
	if err != nil || result.Imported != 2 || result.Existing != 0 || len(result.ReceiptIDs) != 2 {
		t.Fatal(result, err)
	}
	for _, item := range input.Items {
		binding, e := store.LookupSourceOriginal(ctx, item.Binding.Owner, item.Binding.AssetID)
		if e != nil || binding != item.Binding {
			t.Fatal(binding, e)
		}
		// Check the stored payload without using the reader under test.
		var body, created string
		if e := db.QueryRowContext(ctx, "SELECT result, CAST(created_at AS TEXT) FROM asset_upload_receipts WHERE owner_user_id=? AND asset_id=?", binding.Owner, binding.AssetID).Scan(&body, &created); e != nil {
			t.Fatal(e)
		}
		if _, e := time.Parse("2006-01-02T15:04:05.000000Z", created); e != nil {
			t.Fatal(e)
		}
		var receipt struct {
			Item sourceassets.SourceOriginalImportItem
		}
		if e := json.Unmarshal([]byte(body), &receipt); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(receipt.Item.SourceRow, item.SourceRow) || receipt.Item.Original != item.Original || receipt.Item.Projection != item.Projection {
			t.Fatal("hidden original fields or typed bytes lost")
		}
		if _, e = store.LookupSourceOriginal(ctx, "another-owner", binding.AssetID); e == nil {
			t.Fatal("foreign binding read")
		}
	}
	item := input.Items[0]
	if _, err = db.Exec(`UPDATE visual_assets SET display_name='Renamed',revision=revision+1,updated_at='2026-02-02 00:00:00' WHERE id=?`, item.Binding.AssetID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO visual_asset_folders(id,owner_user_id,name,revision,created_at,updated_at)VALUES('synthetic-folder',?,'Folder',0,'2026-01-01','2026-01-01')`, item.Binding.Owner); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE visual_assets SET folder_id='synthetic-folder' WHERE id=?`, item.Binding.AssetID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.LookupSourceOriginal(ctx, item.Binding.Owner, item.Binding.AssetID); err != nil {
		t.Fatal("metadata edit changed physical binding", err)
	}
	result, err = store.ImportSourceOriginals(ctx, input, sourceOriginalChecks(db))
	if err != nil || result.Existing != 2 || result.Imported != 0 {
		t.Fatal("same-source replay", result, err)
	}
	actual, err := ownedAssetRow(ctx, db, item.Binding.Owner, item.Binding.AssetID)
	if err != nil || actual.DisplayName != "Renamed" || actual.Revision != item.Projection.Revision+1 {
		t.Fatal("retry overwrote mutable edits", actual, err)
	}
	if _, err = db.Exec(`UPDATE visual_assets SET project_id='forged-project' WHERE id=?`, item.Binding.AssetID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.LookupSourceOriginal(ctx, item.Binding.Owner, item.Binding.AssetID); err == nil {
		t.Fatal("project scope change accepted")
	}
}

func TestSourceOriginalProjectionVerifierReadsCommittedPlanAndFullBinding(t *testing.T) {
	_, _, db := fixtureAssets(t)
	store := NewSourceOriginalBindings(db)
	input := sourceOriginalInput(1)
	input.Items[0].SourcePlanSHA256 = strings.Repeat("c", 64)
	item := input.Items[0]
	p := coreoriginals.Projection{Owner: item.Binding.Owner, Application: item.Binding.Application, AssetID: item.Binding.AssetID, ProviderReceiptSHA256: input.Origin.ProviderReceiptSHA256, PlanSHA256: item.SourcePlanSHA256, ManifestSHA256: input.Origin.ManifestSHA256, SourceAssetRowSHA256: item.SourceAssetRowSHA256, SourceFingerprint: item.Binding.SourceFingerprint, ContentSHA256: item.Binding.SHA256, ByteSize: item.Binding.ByteSize}
	ctx := context.Background()
	if store.VerifyImportedOriginal(ctx, input.Origin, p) == nil {
		t.Fatal("uncommitted projection accepted")
	}
	if _, err := store.ImportSourceOriginals(ctx, input, sourceOriginalChecks(db)); err != nil {
		t.Fatal(err)
	}
	if err := store.VerifyImportedOriginal(ctx, input.Origin, p); err != nil {
		t.Fatal("actual committed projection rejected", err)
	}
	wrong := p
	wrong.PlanSHA256 = strings.Repeat("f", 64)
	if store.VerifyImportedOriginal(ctx, input.Origin, wrong) == nil {
		t.Fatal("wrong source plan accepted")
	}
	wrong = p
	wrong.SourceFingerprint = strings.Repeat("f", 64)
	if store.VerifyImportedOriginal(ctx, input.Origin, wrong) == nil {
		t.Fatal("wrong source alias accepted")
	}
	if _, err := db.Exec(`UPDATE visual_assets SET byte_size=byte_size+1 WHERE id=?`, p.AssetID); err != nil {
		t.Fatal(err)
	}
	if store.VerifyImportedOriginal(ctx, input.Origin, p) == nil {
		t.Fatal("changed physical projection still attested")
	}
}
