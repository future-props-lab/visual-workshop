package migration

import (
	"context"
	"database/sql"
	"testing"
)

func TestUnavailableOriginalsAreRetainedOnlyInInactiveHistorySlots(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, func(db *sql.DB) {
		sourceRow(t, db, "visual_canvas_reference_mutations", map[string]any{"owner_user_id": "owner-a", "request_id": "old-delivered", "state": "delivered", "change": `{"resource_kind":"canvas","resource_id":"project-a","asset_ids":["old-original"]}`})
		sourceRow(t, db, "visual_snapshot_import_batches", map[string]any{"owner_user_id": "owner-a", "batch_id": "old-copy", "state": "discarded", "result": `{"phases":[]}`})
	})
	if _, err := StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	refs := []BusinessSelector{{OwnerID: "owner-a", AssetID: "old-original", Table: "visual_canvas_reference_mutations", Field: "change"}, {OwnerID: "owner-a", AssetID: "old-copy-original", Table: "visual_snapshot_import_batches", Field: "result"}, {OwnerID: "owner-a", AssetID: "old-response-original", Table: "project_operation_receipts", Field: "result"}}
	if err := verifyUnavailableHistory(ctx, r, "owner-a", refs); err != nil {
		t.Fatal("inactive original history lost", err)
	}
	refs = append(refs, BusinessSelector{OwnerID: "owner-a", AssetID: "current-missing", Table: "visual_canvas_documents", Field: "nodes"})
	if verifyUnavailableHistory(ctx, r, "owner-a", refs) == nil {
		t.Fatal("missing current original silently skipped")
	}
}
func TestUnavailableOriginalsCannotHideUnfinishedSourceMutation(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, func(db *sql.DB) {
		sourceRow(t, db, "visual_canvas_reference_mutations", map[string]any{"owner_user_id": "owner-a", "request_id": "unfinished", "state": "preparing", "change": `{"resource_kind":"canvas","resource_id":"project-a","asset_ids":["old-original"]}`})
	})
	if _, err := StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	if verifyUnavailableHistory(ctx, r, "owner-a", []BusinessSelector{{OwnerID: "owner-a", AssetID: "old-original", Table: "visual_canvas_reference_mutations", Field: "change"}}) == nil {
		t.Fatal("unfinished source operation treated as inactive history")
	}
}
