package migration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Insert a real row into the frozen schema, supplying neutral synthetic values
// for unrelated required fields. This is a DB/selector test, NOT a claim that
// every Source HTTP/Pydantic entry point has been revalidated.
func sourceRow(t *testing.T, db *sql.DB, table string, values map[string]any) {
	t.Helper()
	rows, e := db.Query("PRAGMA table_info(" + quote(table) + ")")
	if e != nil {
		t.Fatal(e)
	}
	cols := []string{}
	args := []any{}
	for rows.Next() {
		var cid, nn, pk int
		var name, kind string
		var def any
		if rows.Scan(&cid, &name, &kind, &nn, &def, &pk) != nil {
			t.Fatal("columns")
		}
		value, exists := values[name]
		if !exists && nn == 0 {
			continue
		}
		if !exists && def != nil {
			continue
		}
		if !exists {
			switch kind {
			case "INTEGER", "BOOLEAN":
				value = 0
			case "JSON":
				value = "{}"
			default:
				value = "synthetic"
			}
		}
		cols = append(cols, quote(name))
		args = append(args, value)
	}
	rows.Close()
	place := strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")
	execSQL(t, db, "INSERT INTO "+quote(table)+"("+strings.Join(cols, ",")+") VALUES("+place+")", args...)
}
func completeRows(t *testing.T, db *sql.DB) {
	sourceRow(t, db, "visual_asset_cards", map[string]any{"id": "card-a", "owner_user_id": "owner-a", "project_id": nil, "data": `{"adopted_asset_id":"card-image","voice_asset_id":"card-voice"}`, "media_projects": `{"card-image":"project-a","card-voice":"project-a"}`})
	sourceRow(t, db, "visual_asset_cards", map[string]any{"id": "card-b", "owner_user_id": "owner-b", "project_id": nil, "data": `{"adopted_asset_id":"other-account-image"}`, "media_projects": `{"other-account-image":"project-b"}`})
	sourceRow(t, db, "visual_generation_tasks", map[string]any{"id": "task-a", "owner_user_id": "owner-a", "project_id": "project-a", "request_payload": `{"reference_asset_ids":["task-input"],"input_snapshot":[{"asset_id":"task-provenance"}]}`, "input_revision": `{"references":{"design_references":[{"asset_id":"task-design","card_id":"card-a"}]} }`, "result_asset_id": "task-result"})
	sourceRow(t, db, "visual_generation_batches", map[string]any{"id": "batch-a", "owner_user_id": "owner-a", "project_id": "project-a", "child_task_ids": `["task-a"]`, "source_items": `[{"asset_id":"batch-input"}]`, "result_asset_id": "batch-result"})
	sourceRow(t, db, "visual_node_outputs", map[string]any{"id": "output-a", "project_id": "project-a", "node_id": "node-a", "input_snapshot": `[{"asset_id":"output-history-input"}]`, "input_revision": `{"references":{"reference_asset_ids":["output-old-reference"]}}`, "asset_id": "output-original", "inspection_asset_id": "output-inspection", "generation_task_id": "task-a"})
	sourceRow(t, db, "visual_previs_scenes", map[string]any{"id": "scene-a", "project_id": "project-a", "document": `{"objects":[{"asset":{"path":"assets/project-models/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa.glb"}}]}`})
	sourceRow(t, db, "visual_scripts", map[string]any{"project_id": "project-a", "episodes": `[{"scenes":[{"scene_card_id":"card-a","shots":[]}]}]`})
	sourceRow(t, db, "visual_storyboards", map[string]any{"project_id": "project-a", "shots": `[{"card_ids":["card-a"],"previs":{"scene_id":"scene-a","overrides":{}}}]`})
	sourceRow(t, db, "visual_creation_links", map[string]any{"project_id": "project-a", "scenes": `[{"card_id":"card-a","previs_scene_id":"scene-a"}]`, "objects": "[]"})
	sourceRow(t, db, "visual_project_settings", map[string]any{"id": "setting-a", "project_id": "project-a", "card_id": "card-a"})
	sourceRow(t, db, "visual_generation_decisions", map[string]any{"id": "plan-a", "state": "preparing", "owner_user_id": "owner-a", "project_id": "project-a", "source_path": "/v1/visual-workshop/projects/project-a/generation-tasks", "source_assertion": "private-not-an-asset"})
	sourceRow(t, db, "visual_generation_dispatches", map[string]any{"task_id": "task-a", "owner_user_id": "owner-a", "plan_id": "plan-a", "pending_receipt_id": "pending-output-receipt", "pending_asset_id": "unconfirmed-output"})
	sourceRow(t, db, "visual_composition_dispatches", map[string]any{"batch_id": "batch-a", "owner_user_id": "owner-a", "plan": `{"items":[{"asset_id":"grid-input"}]}`, "pending_receipt_id": "pending-grid-receipt", "pending_asset_id": "unconfirmed-grid"})
	sourceRow(t, db, "visual_canvas_reference_mutations", map[string]any{"owner_user_id": "owner-a", "request_id": "mutation-a", "change": `{"resource_kind":"canvas","resource_id":"deleted-project","asset_ids":["deleted-project-original"],"carried_asset_ids":["old-pin"]}`})
	sourceRow(t, db, "project_operation_receipts", map[string]any{"owner_user_id": "owner-a", "resource_kind": "visual", "resource_id": "project-a", "request_id": "operation-a", "result": `{"nodes":[{"asset_id":"deleted-node-original"}],"revision":1}`})
	sourceRow(t, db, "visual_card_cleanups", map[string]any{"owner_user_id": "owner-a", "request_id": "cleanup-a", "changed_cards": `[{"adopted_asset_id":"historical-card-image"}]`})
	sourceRow(t, db, "visual_card_cleanup_files", map[string]any{"owner_user_id": "owner-a", "request_id": "cleanup-a", "asset_id": "cleanup-original"})
	sourceRow(t, db, "visual_acceptance_templates", map[string]any{"id": "template-a", "owner_user_id": "owner-a", "document": `{"criteria":[{"reference_asset_ids":["template-reference"]}]}`})
	sourceRow(t, db, "visual_acceptance_standards", map[string]any{"project_id": "project-a", "owner_user_id": "owner-a", "draft": `{"criteria":[{"reference_asset_ids":["draft-reference"]}]}`})
	sourceRow(t, db, "visual_acceptance_standard_versions", map[string]any{"id": "standard-a", "owner_user_id": "owner-a", "project_id": "project-a", "version": 1, "document": `{"criteria":[{"reference_asset_ids":["published-reference"]}]}`})
	sourceRow(t, db, "visual_acceptance_runs", map[string]any{"id": "run-a", "standard_id": "standard-a", "owner_user_id": "owner-a", "project_id": "project-a", "output_id": "output-a", "snapshot": `{"criteria":[{"reference_asset_ids":["run-criterion"]}],"output":{"asset_id":"run-output"}}`, "evidence": `[{"asset_id":"run-sample","source_asset_id":"run-source"}]`})
	sourceRow(t, db, "visual_review_dispatches", map[string]any{"run_id": "run-a", "owner_user_id": "owner-a", "executor": `{"agent_plan":{"project_id":"project-a","media":[{"asset_id":"agent-media"}],"files":[{"id":"agent-file"}],"evidence":[{"asset_id":"agent-frame","source_asset_id":"agent-source"}],"task":{"criteria":[{"reference_asset_ids":["agent-criterion"]}],"output":{"asset_id":"agent-output"}}}}`})
	sourceRow(t, db, "visual_snapshot_import_batches", map[string]any{"owner_user_id": "owner-a", "batch_id": "copy-batch", "state": "published", "result": `{"public":{"project":{"id":"copied-project"}},"phases":[[{"table":"visual_node_outputs","values":{"project_id":"copied-project","asset_id":"snapshot-old-original","input_snapshot":[{"asset_id":"snapshot-old-input"}]}}]]}`})
	sourceRow(t, db, "visual_project_copies", map[string]any{"owner_user_id": "owner-a", "request_id": "copy-request", "source_project_id": "project-a", "batch_id": "copy-batch"})
}
func TestSourceBusinessWholeDatabaseReferenceProof(t *testing.T) {
	r := fixture(t, func(db *sql.DB) { completeRows(t, db) })
	receipt, e := StageSourceBusiness(context.Background(), r)
	if e != nil {
		t.Fatal(e)
	}
	if receipt.Version != 2 || receipt.DatabaseReferences == nil || !receipt.DatabaseReferences.Complete || receipt.DatabaseReferences.Owners != 2 || receipt.DatabaseReferences.Scope != "known_visual_business_database" || receipt.DatabaseReferences.ArchivedTables["future_private_archive"] != 1 || len(receipt.DatabaseReferences.ExternalRequirements) == 0 {
		t.Fatal("missing bounded proof")
	}
	got := map[string]BusinessSelector{}
	coverage, e := SelectSourceBusiness(context.Background(), r, "owner-a", func(s BusinessSelector) error { got[s.AssetID] = s; return nil })
	if e != nil || !coverage.ReferenceComplete || len(coverage.Uncovered) != 0 {
		t.Fatal(coverage.Uncovered, e)
	}
	for _, id := range []string{"card-image", "card-voice", "task-input", "task-provenance", "task-design", "task-result", "batch-input", "batch-result", "output-history-input", "output-old-reference", "output-original", "output-inspection", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "unconfirmed-output", "grid-input", "unconfirmed-grid", "deleted-project-original", "old-pin", "deleted-node-original", "historical-card-image", "cleanup-original", "template-reference", "draft-reference", "snapshot-old-original", "snapshot-old-input", "run-criterion", "run-output", "run-sample", "run-source", "agent-media", "agent-file", "agent-frame", "agent-source", "agent-criterion", "agent-output"} {
		if got[id].AssetID != id {
			t.Error("missing typed history", id)
		}
	}
	if _, ok := got["other-account-image"]; ok {
		t.Fatal("cross-account selector")
	}
	if !got["deleted-project-original"].Archived || got["deleted-project-original"].ProjectID != "deleted-project" || !got["snapshot-old-original"].Archived || got["snapshot-old-original"].ProjectID != "copied-project" {
		t.Fatal("historical project scope discarded")
	}
	if got["unconfirmed-output"].ProjectID != "project-a" {
		t.Fatal("lost dispatch scope")
	}
	// A restart verifies the same full private digest without granting execution.
	if _, e := VerifySourceBusiness(context.Background(), r); e != nil {
		t.Fatal(e)
	}
}
func TestSourceBusinessReferenceOwnershipAndProofFailures(t *testing.T) {
	cases := map[string]func(*testing.T, *sql.DB){
		"setting borrows card": func(t *testing.T, db *sql.DB) { execSQL(t, db, `UPDATE visual_project_settings SET card_id='card-b'`) },
		"card media project wrong account": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE visual_asset_cards SET media_projects='{"card-image":"project-b"}' WHERE id='card-a'`)
		},
		"snapshot nested foreign owner": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE visual_snapshot_import_batches SET result='{"public":{"project":{"id":"copy"}},"phases":[[{"table":"visual_asset_cards","values":{"owner_user_id":"owner-b","data":{"adopted_asset_id":"foreign"}}}]]}'`)
		},
		"retention scope foreign owner": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE visual_canvas_reference_mutations SET change='{"resource_kind":"canvas","resource_id":"project-b","asset_ids":[]}'`)
		},
		"snapshot unknown table": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE visual_snapshot_import_batches SET result='{"phases":[[{"table":"future_private_archive","values":{"asset_id":"unknown"}}]]}'`)
		},
		"overlarge JSON never silently skipped": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE visual_generation_tasks SET request_payload=?`, `{"prompt":"`+strings.Repeat("x", 16<<20)+`"}`)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t, func(db *sql.DB) { completeRows(t, db); mutate(t, db) })
			if _, e := StageSourceBusiness(context.Background(), r); e == nil {
				t.Fatal("unproven reference closure completed")
			}
			if _, e := os.Stat(filepath.Join(r.StageRoot, "source.db")); e != nil {
				t.Fatal("original lost")
			}
			if _, e := os.Stat(filepath.Join(r.StageRoot, "receipt.json")); !os.IsNotExist(e) {
				t.Fatal("completion receipt published")
			}
		})
	}
}
func TestSourceBusinessProofTamperAndVersionOneCompatibility(t *testing.T) {
	r := fixture(t, nil)
	receipt, e := StageSourceBusiness(context.Background(), r)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(r.StageRoot, "receipt.json")
	receipt.DatabaseReferences.References++
	raw, _ := json.Marshal(receipt)
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = VerifySourceBusiness(context.Background(), r); e == nil {
		t.Fatal("changed proof accepted")
	}
	receipt.Version = 1
	receipt.DatabaseReferences = nil
	raw, _ = json.Marshal(receipt)
	os.WriteFile(path, raw, 0600)
	prior, e := VerifySourceBusiness(context.Background(), r)
	if e != nil || prior.DatabaseReferences != nil {
		t.Fatal("legacy receipt forged new proof", e)
	}
}
func TestSourceBusinessJSONPolicyExhaustiveAndNoUnknownSemantics(t *testing.T) {
	r := fixture(t, nil)
	if _, e := StageSourceBusiness(context.Background(), r); e != nil {
		t.Fatal(e)
	}
	coverage, e := SelectSourceBusiness(context.Background(), r, "owner-a", func(BusinessSelector) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	if !coverage.ReferenceComplete || len(coverage.ArchivedFields) != 2 {
		t.Fatal(fmt.Sprint(coverage.ArchivedFields), e)
	}
	if coverage.ArchiveTables["future_private_archive"] != 1 {
		t.Fatal("unknown table no archive fact")
	}
}
