package migration

import (
	"context"
	"database/sql"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"strings"
	"testing"
)

func TestCompressedHistoricalReceiptRetainsOriginalReferences(t *testing.T) {
	r := fixture(t, func(db *sql.DB) {
		completeRows(t, db)
		raw := []byte(`{"nodes":[{"asset_id":"deleted-node-original","title":"` + strings.Repeat("history", 2000) + `"}],"revision":1}`)
		stored, e := operations.EncodeResult(raw)
		if e != nil || len(stored) >= len(raw) {
			t.Fatal(e)
		}
		execSQL(t, db, `UPDATE project_operation_receipts SET result=?`, string(stored))
	})
	if _, e := StageSourceBusiness(context.Background(), r); e != nil {
		t.Fatal(e)
	}
	found := false
	_, e := SelectSourceBusiness(context.Background(), r, "owner-a", func(s BusinessSelector) error {
		if s.AssetID == "deleted-node-original" {
			found = true
		}
		return nil
	})
	if e != nil || !found {
		t.Fatal("compressed history lost material reference", e)
	}
}

func TestExpiredHistoricalResultDoesNotRequireDiscardedMaterialReferences(t *testing.T) {
	marker := `{"__fpl_go_receipt__":{"schema_version":2,"state":"completed","result_sha256":"` + strings.Repeat("a", 64) + `"}}`
	r := fixture(t, func(db *sql.DB) {
		completeRows(t, db)
		execSQL(t, db, `UPDATE project_operation_receipts SET result=?`, marker)
	})
	if _, e := StageSourceBusiness(context.Background(), r); e != nil {
		t.Fatal(e)
	}
	found := map[string]bool{}
	_, e := SelectSourceBusiness(context.Background(), r, "owner-a", func(s BusinessSelector) error { found[s.AssetID] = true; return nil })
	if e != nil || found["deleted-node-original"] || !found["card-image"] {
		t.Fatal("retired receipt changed current material closure", e)
	}
}
