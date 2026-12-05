package storage

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestCanvasHistoryMaterialSnapshotKeepsOutputsAndActivePaidInputs(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	// All rows are synthetic and use the original tables/columns. No model,
	// Assets mutation or queue admission occurs while reading these facts.
	output := func(id, node, asset string) {
		t.Helper()
		_, err := s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,inspection_asset_id,source,source_key,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,?,1,'image',?,'inspection','upload',?, ?, ?,0,?)`, id, p.ID, node, asset, id, `[{"asset_id":"snapshot"}]`, `{"references":{"design_references":[{"asset_id":"design"}]},"resolved_inputs":[{"asset_id":"resolved"}]}`, stamp())
		if err != nil {
			t.Fatal(err)
		}
	}
	output("kept-output", "kept-node", "old-image")
	output("deleted-output", "deleted-node", "do-not-carry-removed-node")
	activeInputs := []string{}
	task := func(id, owner, state string, retained bool) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"reference_asset_id": id + "-reference", "audio_asset_ids": []string{id + "-audio"}})
		revision, _ := json.Marshal(map[string]any{"resolved_inputs": []map[string]string{{"asset_id": id + "-resolved"}}})
		if retained {
			activeInputs = append(activeInputs, id+"-reference", id+"-audio", id+"-resolved")
		}
		_, err := s.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,input_revision,status,progress,revision,created_at,updated_at) VALUES(?,?,?,'synthetic','image','Synthetic','no-model',?,?,?,0,0,?,?)`, id, owner, p.ID, string(payload), string(revision), state, stamp(), stamp())
		if err != nil {
			t.Fatal(err)
		}
	}
	task("paid-queued", "owner", "queued", true)
	task("paid-submitting", "owner", "submitting", true)
	task("paid-pending", "owner", "pending", true)
	task("paid-processing", "owner", "processing", true)
	task("completed", "owner", "completed", false)
	task("foreign", "foreign", "processing", false)
	batch := func(id, owner, kind, state, asset string) {
		t.Helper()
		raw, _ := json.Marshal([]map[string]string{{"asset_id": asset}})
		_, err := s.db.Exec(`INSERT INTO visual_generation_batches(id,owner_user_id,project_id,batch_kind,grid_size,grid_output,child_task_ids,source_items,status,completed_count,failed_count,cancelled_count,revision,created_at,updated_at) VALUES(?,?,?, ?,1,'image','[]',?,?,0,0,0,0,?,?)`, id, owner, p.ID, kind, string(raw), state, stamp(), stamp())
		if err != nil {
			t.Fatal(err)
		}
	}
	batch("active-composition", "owner", "composition", "processing", "composition-source")
	batch("queued-composition", "owner", "composition", "queued", "composition-queued")
	batch("finished-composition", "owner", "composition", "completed", "skip-finished")
	batch("other-kind", "owner", "generation", "queued", "skip-kind")
	batch("foreign-batch", "foreign", "composition", "queued", "skip-foreign")
	want := append([]string{"composition-source", "composition-queued", "design", "inspection", "old-image", "resolved", "snapshot"}, activeInputs...)
	slices.Sort(want)
	result, err := s.HistoryCanvasAssets(ctx, "owner", p.ID, []string{"kept-node"}, "")
	if err != nil || !reflect.DeepEqual(result, want) {
		t.Fatal(result, want, err)
	}
	result, err = s.HistoryCanvasAssets(ctx, "owner", p.ID, []string{"kept-node"}, "kept-output")
	omitted := append([]string{"composition-source", "composition-queued"}, activeInputs...)
	slices.Sort(omitted)
	if err != nil || !reflect.DeepEqual(result, omitted) {
		t.Fatal("omit only selected output; active requests must remain", result, err)
	}
	if _, err = s.HistoryCanvasAssets(ctx, "foreign", p.ID, []string{"kept-node"}, ""); err == nil {
		t.Fatal("foreign account read history materials")
	}
	// Malformed historical data fails without dropping its original bytes.
	bad := `{"resolved_inputs":[{"asset_id":123}]}`
	if _, err = s.db.Exec(`UPDATE visual_node_outputs SET input_revision=? WHERE id='kept-output'`, bad); err != nil {
		t.Fatal(err)
	}
	if _, err = s.HistoryCanvasAssets(ctx, "owner", p.ID, []string{"kept-node"}, ""); err == nil {
		t.Fatal("malformed history was silently ignored")
	}
	var read string
	if err = s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id='kept-output'`).Scan(&read); err != nil || read != bad {
		t.Fatal("history reader rewrote source", read, err)
	}
	canvas, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil || canvas.Revision != 0 || string(canvas.Nodes) != "[]" {
		t.Fatal("history query changed canvas", canvas, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.HistoryCanvasAssets(canceled, "owner", p.ID, nil, ""); err == nil {
		t.Fatal("canceled history query continued")
	}
	// A text edit can coexist with unrelated legacy output rows and active paid
	// inputs. It neither rewrites their frozen JSON nor resubmits any task.
	if _, err = s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 0, "live draft"), func(context.Context) error { return nil }); err != nil {
		t.Fatal("existing paid-input facts blocked safe live edit", err)
	}
	if err = s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id='kept-output'`).Scan(&read); err != nil || read != bad {
		t.Fatal("live edit rewrote unrelated history", err)
	}
}
