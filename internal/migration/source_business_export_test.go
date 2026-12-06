package migration

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExportBusinessSelectionRetainsHistoricalSlotsAndDoesNotOverwriteConflicts(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, nil)
	if _, err := StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(filepath.Dir(r.StageRoot), "selection.json")
	receipt, err := ExportSourceBusinessSelection(ctx, r, "owner-a", output)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var selection SourceBusinessSelection
	if json.Unmarshal(raw, &selection) != nil || selection.OwnerID != "owner-a" || selection.SourceSHA256 != r.Database.SHA256 || !selection.Coverage.ReferenceComplete {
		t.Fatal("selection binding")
	}
	found := map[string]bool{}
	for _, s := range selection.Selectors {
		if s.OwnerID != "owner-a" || s.ProjectID != "project-a" {
			t.Fatal("cross-account selection")
		}
		found[s.AssetID] = true
	}
	for _, id := range []string{"current-owner-a", "active-owner-a", "historical-owner-a"} {
		if !found[id] {
			t.Fatal("lost historical reference", id)
		}
	}
	retry, err := ExportSourceBusinessSelection(ctx, r, "owner-a", output)
	if err != nil || receipt.SHA256 != retry.SHA256 {
		t.Fatal("retry", err)
	}
	if _, err = ExportSourceBusinessSelection(ctx, r, "owner-b", output); err == nil {
		t.Fatal("conflicting owner replaced output")
	}
	after, _ := os.ReadFile(output)
	if string(after) != string(raw) {
		t.Fatal("conflict damaged evidence")
	}
	info, _ := os.Stat(output)
	if info.Mode().Perm() != 0600 {
		t.Fatal("private selection exposed")
	}
}

func TestFailedBusinessSelectionPublishesNoPartialFile(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, func(db *sql.DB) {
		execSQL(t, db, `UPDATE visual_canvas_documents SET nodes='[{"asset_id":"first","kind":"image","generation_draft":{"reference_asset_ids":["https://unapproved.invalid/ref"]}}]' WHERE project_id='project-a'`)
	})
	// The owning provider can reject the invalid slot during staging itself;
	// an attempted export must still leave no final selector evidence.
	_, _ = StageSourceBusiness(ctx, r)
	output := filepath.Join(filepath.Dir(r.StageRoot), "failed-selection.json")
	if _, err := ExportSourceBusinessSelection(ctx, r, "owner-a", output); err == nil {
		t.Fatal("unrecognized selector published")
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		t.Fatal("failed selection left final file")
	}
}

func TestExportBusinessSelectionDeduplicatesLocatorsAndCountsEveryOccurrence(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, func(db *sql.DB) {
		for _, id := range []string{"history-one", "history-two"} {
			sourceRow(t, db, "visual_generation_tasks", map[string]any{"id": id, "owner_user_id": "owner-a", "project_id": "project-a", "request_payload": `{"reference_asset_ids":["shared-original"]}`})
		}
	})
	if _, err := StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(filepath.Dir(r.StageRoot), "deduplicated.json")
	receipt, err := ExportSourceBusinessSelection(ctx, r, "owner-a", output)
	if err != nil {
		t.Fatal(err)
	}
	var selection SourceBusinessSelection
	raw, _ := os.ReadFile(output)
	if json.Unmarshal(raw, &selection) != nil {
		t.Fatal("selection decode")
	}
	occurrences := 0
	for _, s := range selection.Selectors {
		if s.AssetID == "shared-original" && s.Table == "visual_generation_tasks" && s.Field == "request_payload" {
			occurrences++
		}
	}
	if occurrences != 1 || receipt.Occurrences != int64(receipt.Selectors)+1 || selection.Occurrences != receipt.Occurrences {
		t.Fatal("duplicate history lost or inflated", occurrences, receipt.Occurrences, receipt.Selectors)
	}
}
