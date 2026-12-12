package storage

import (
	"context"
	"testing"

	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
)

func TestOrganizationRejectsUnmintedEvidenceWithoutWriting(t *testing.T) {
	_, _, db := fixtureAssets(t)
	store := NewSourceOriginalBindings(db)
	checks := sourceassets.SourceOrganizationChecks{CheckStaging: func(context.Context) error { return nil }, VerifyScope: func(context.Context, coreoriginals.OrganizationSnapshot) error { return nil }}
	if _, err := store.ImportSourceOrganization(context.Background(), "original", []coreoriginals.OrganizationEvidence{{}}, nil, checks); err == nil {
		t.Fatal("raw DTO became source authority")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM visual_asset_folders`).Scan(&n); err != nil || n != 0 {
		t.Fatal("unverified source wrote folders")
	}
}
