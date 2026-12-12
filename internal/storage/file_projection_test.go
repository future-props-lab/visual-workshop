package storage

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
)

func TestFileProjectionPreservesUploadAndGenerationErrors(t *testing.T) {
	files, projectID, _ := projectFilesFixture(t)
	ctx := context.Background()
	upload := func(q query, owner string) error {
		return projectWritable(ctx, q, owner, projectID)
	}
	generation := func(q query, owner string) error {
		return resultProjectWritable(ctx, q, generationresult.Request{Owner: owner, Project: projectID})
	}
	check := func(err error, status int, code string) {
		t.Helper()
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Status != status || problem.Code != code {
			t.Fatalf("expected %d %s, got %v", status, code, err)
		}
	}
	check(upload(files.DB, "other-owner"), 503, "project_scope_unverified")
	if err := generation(files.DB, "other-owner"); err != sql.ErrNoRows {
		t.Fatalf("missing generation set: %v", err)
	}
	if err := upload(files.DB, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := generation(files.DB, "owner"); err != nil {
		t.Fatal(err)
	}
	tx, err := files.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Older rows can have a mismatched service on the intent. A prepared
	// change to an existing set must still block both publication paths.
	if _, err = tx.Exec(`INSERT INTO asset_reference_intents(id,owner_user_id,service_id,request_id,reference_set_id,
 expected_resource_revision,payload_sha256,state,prepared_result,created_at,updated_at)
 SELECT 'pending','owner','legacy','update',id,0,'digest','prepared','{}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP
 FROM asset_reference_sets WHERE owner_user_id='owner' AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, projectID); err != nil {
		t.Fatal(err)
	}
	check(upload(tx, "owner"), 409, "visual_project_deletion_pending")
	check(generation(tx, "owner"), 409, "visual_canvas_pending")
	// Publication does not consume a revision, including a corrupt legacy value.
	if _, err = tx.Exec(`UPDATE asset_reference_sets SET deleted=1,resource_revision='not-an-integer' WHERE resource_id=?`, projectID); err != nil {
		t.Fatal(err)
	}
	// A deleted canvas is authoritative even when its intent cannot be read.
	if _, err = tx.Exec(`ALTER TABLE asset_reference_intents RENAME TO unavailable_intents`); err != nil {
		t.Fatal(err)
	}
	check(upload(tx, "owner"), 404, "not_found")
	check(generation(tx, "owner"), 409, "generation_result_conflict")
}
