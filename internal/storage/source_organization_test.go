package storage

import (
	"context"
	"database/sql"
	"testing"

	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func TestOrganizationRowsPreserveIDsRevisionsAndRefuseConflictingExistingFacts(t *testing.T) {
	_, _, db := fixtureAssets(t)
	ctx := context.Background()
	folder := coreoriginals.OrganizationSnapshot{Table: "visual_asset_folders", Folder: &coreoriginals.FolderSnapshot{ID: "source-folder", OwnerID: "original", Name: "原始文件夹", Revision: 9007199254740993, CreatedAt: "2026-01-01 00:00:00", UpdatedAt: "2026-01-02 00:00:00"}}
	if err := sqlite.Transaction(ctx, db, func(tx *sql.Tx) error { return insertOrganizationFact(ctx, tx, folder) }); err != nil {
		t.Fatal(err)
	}
	if err := sqlite.Transaction(ctx, db, func(tx *sql.Tx) error { return insertOrganizationFact(ctx, tx, folder) }); err != nil {
		t.Fatal("identical stopped retry", err)
	}
	var name string
	var revision int64
	if err := db.QueryRow(`SELECT name,revision FROM visual_asset_folders WHERE id='source-folder'`).Scan(&name, &revision); err != nil || name != "原始文件夹" || revision != 9007199254740993 {
		t.Fatal("source folder values lost")
	}
	conflicting := folder
	changed := *folder.Folder
	changed.Name = "conflicting saved work"
	conflicting.Folder = &changed
	if err := sqlite.Transaction(ctx, db, func(tx *sql.Tx) error { return insertOrganizationFact(ctx, tx, conflicting) }); err == nil {
		t.Fatal("existing folder overwritten")
	}
	if err := db.QueryRow(`SELECT name FROM visual_asset_folders WHERE id='source-folder'`).Scan(&name); err != nil || name != "原始文件夹" {
		t.Fatal("conflict damaged original")
	}
}
func TestOrganizationRejectsUnmintedEvidenceWithoutWriting(t *testing.T) {
	_, _, db := fixtureAssets(t)
	store := SourceOriginalBindings{DB: db}
	checks := SourceOrganizationChecks{CheckStaging: func(context.Context) error { return nil }, VerifyScope: func(context.Context, coreoriginals.OrganizationSnapshot) error { return nil }}
	if _, err := store.ImportSourceOrganization(context.Background(), "original", []coreoriginals.OrganizationEvidence{{}}, nil, checks); err == nil {
		t.Fatal("raw DTO became source authority")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM visual_asset_folders`).Scan(&n); err != nil || n != 0 {
		t.Fatal("unverified source wrote folders")
	}
}
