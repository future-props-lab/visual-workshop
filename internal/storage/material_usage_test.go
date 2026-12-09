package storage

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	"github.com/google/uuid"
)

func TestMaterialUsageCollectsFrozenReferencesAndActiveProjects(t *testing.T) {
	s, _, _ := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	a, b, c, d := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	e, f, g, h, i, j := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,inspection_asset_id,text,source,source_key,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,'n',1,'image',?,?,NULL,'generated',?,?,?,0,?)`, uuid.NewString(), p.ID, a, b, "node-1", `{"references":["`+c+`"]}`, `{"prompt":"`+d+`"}`, stamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at) VALUES(?,?,'场景',1,?,0,?,?)`, uuid.NewString(), p.ID, `{"objects":[{"asset":{"path":"assets/project-models/`+e+`.glb"}}]}`, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,revision=4 WHERE project_id=?`, `[{"id":"n","generation_draft":{"prompt_versions":[{"references":["`+f+`"]}]}}]`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,input_revision,result_asset_id,status,progress,revision,created_at,updated_at) VALUES(?,'owner',?,'image','image','p','m',?,?,?,'processing',0,0,?,?)`, uuid.NewString(), p.ID, `{"asset_id":"`+g+`"}`, `{"reference":"`+h+`"}`, i, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_generation_batches(id,owner_user_id,project_id,batch_kind,grid_size,grid_output,child_task_ids,source_items,status,completed_count,failed_count,cancelled_count,result_asset_id,revision,created_at,updated_at) VALUES(?,'owner',?,'generation',1,'nodes','[]',?,'queued',0,0,0,?,0,?,?)`, uuid.NewString(), p.ID, `{"asset":"`+j+`"}`, `{"asset":"`+i+`"}`, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	raw, err := (MaterialUsage{Projects: s}).Read(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Frozen    []string         `json:"frozen_asset_ids"`
		Active    []string         `json:"active_project_ids"`
		Revisions map[string]int64 `json:"project_revisions"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	want := []string{a, b, c, d, e, f, g, h, i, j}
	sort.Strings(want)
	if len(out.Frozen) != len(want) {
		t.Fatal(out.Frozen)
	}
	for index, id := range want {
		if out.Frozen[index] != id {
			t.Fatal("frozen", out.Frozen, index, id)
		}
	}
	if len(out.Active) != 1 || out.Active[0] != p.ID {
		t.Fatal("active", out.Active)
	}
	if out.Revisions[p.ID] != 4 {
		t.Fatal("revisions", out.Revisions)
	}
}
