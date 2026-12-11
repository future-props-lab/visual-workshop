package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func TestUploadedCanvasOutputFreezesExactUpstreamAndKeepsPriorHistory(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,input_snapshot,is_final,created_at) VALUES('upstream',?,'source',3,'image','original-upstream','uploaded','upstream','[]',1,?)`, p.ID, stamp()); err != nil {
		t.Fatal(err)
	}
	current, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	candidate := current
	candidate.Nodes = json.RawMessage(`[{"id":"target","kind":"video","asset_id":"upload-a","output_sequence":5,"generation_draft":{"prompt":"上传时输入","reference_asset_ids":["still"]}},{"id":"source","kind":"image","asset_id":"original-upstream"}]`)
	candidate.Edges = json.RawMessage(`[{"id":"edge","source_node_id":"source","target_node_id":"target","binding":"final","output_id":null}]`)
	if err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error { return registerCanvasUploads(ctx, tx, current, &candidate) }); err != nil {
		t.Fatal(err)
	}
	var id, frozen string
	var version int
	if err := s.db.QueryRow(`SELECT id,version,input_revision FROM visual_node_outputs WHERE project_id=? AND node_id='target'`, p.ID).Scan(&id, &version, &frozen); err != nil || version != 6 {
		t.Fatal(id, version, err)
	}
	var revision struct {
		Status   string
		Resolved []entityedit.Item `json:"resolved_inputs"`
	}

	// Compare the exact JSON record, not a current-canvas reconstruction.
	var value map[string]json.RawMessage
	if err = json.Unmarshal([]byte(frozen), &value); err != nil {
		t.Fatal(err)
	}
	var refs map[string]json.RawMessage
	json.Unmarshal(value["references"], &refs)
	var edges []entityedit.Item
	json.Unmarshal(refs["incoming_edges"], &edges)
	if len(edges) != 1 || canvasItemString(edges[0], "binding") != "fixed" || canvasItemString(edges[0], "output_id") != "upstream" {
		t.Fatal(frozen)
	}
	if err = json.Unmarshal([]byte(frozen), &revision); err != nil || revision.Status != "complete" || len(revision.Resolved) != 1 || canvasItemString(revision.Resolved[0], "asset_id") != "original-upstream" {
		t.Fatal(frozen, err)
	}
	var nodes []entityedit.Item
	json.Unmarshal(candidate.Nodes, &nodes)
	if canvasItemString(nodes[0], "final_output_id") != id || string(nodes[0]["final_version"]) != "6" || string(nodes[0]["approved"]) != "false" {
		t.Fatal(string(candidate.Nodes))
	}
	// A second upload keeps the first immutable record and advances from both
	// the ledger and the preserved output_sequence.
	current = candidate
	json.Unmarshal(candidate.Nodes, &nodes)
	canvasSet(nodes[0], "asset_id", "upload-b")
	candidate.Nodes, _ = json.Marshal(nodes)
	if err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error { return registerCanvasUploads(ctx, tx, current, &candidate) }); err != nil {
		t.Fatal(err)
	}
	var count, finals, max int
	if err := s.db.QueryRow(`SELECT count(*),SUM(is_final),MAX(version) FROM visual_node_outputs WHERE project_id=? AND node_id='target'`, p.ID).Scan(&count, &finals, &max); err != nil || count != 2 || finals != 1 || max != 7 {
		t.Fatal(count, finals, max, err)
	}
	var kept string
	if err = s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id=?`, id).Scan(&kept); err != nil || kept != frozen {
		t.Fatal("prior immutable input changed", err)
	}
}
func TestUploadOutputFailureRollsBackFinalSelectionAndRetainsOriginal(t *testing.T) {
	for _, mode := range []string{"insert-rejected", "old-final-ignored"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture(t)
			p := createCanvasProject(t, s)
			ctx := context.Background()
			if _, err := s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,input_snapshot,is_final,created_at) VALUES('old',?,'node',1,'image','original','uploaded','old','[]',1,?)`, p.ID, stamp()); err != nil {
				t.Fatal(err)
			}
			trigger := `CREATE TRIGGER reject_new_output BEFORE INSERT ON visual_node_outputs BEGIN SELECT RAISE(ABORT,'synthetic'); END`
			if mode == "old-final-ignored" {
				trigger = `CREATE TRIGGER reject_new_output BEFORE UPDATE ON visual_node_outputs BEGIN SELECT RAISE(IGNORE); END`
			}
			if _, err := s.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			current, _ := s.Canvas(ctx, "owner", p.ID)
			current.Nodes = json.RawMessage(`[{"id":"node","kind":"image","asset_id":"original","output_sequence":1,"final_output_id":"old","final_version":1}]`)
			candidate := current
			candidate.Nodes = json.RawMessage(`[{"id":"node","kind":"image","asset_id":"new","output_sequence":1,"final_output_id":"old","final_version":1}]`)
			if err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error { return registerCanvasUploads(ctx, tx, current, &candidate) }); err == nil {
				t.Fatal("unconfirmed output write acknowledged")
			}
			var count, finals int
			if err := s.db.QueryRow(`SELECT count(*),SUM(is_final) FROM visual_node_outputs WHERE project_id=?`, p.ID).Scan(&count, &finals); err != nil || count != 1 || finals != 1 {
				t.Fatal("failed upload changed original history", count, finals, err)
			}
		})
	}
}
