package storage

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"strings"
	"testing"
)

func TestCreativeDetailsReadHistoricalCardsOutputsAndRejectForeignScope(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, e := s.Create(ctx, "owner", "detail", project.CreateInput{Title: "Read details", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	insertDeletionCard(t, s.db, "11111111-1111-4111-8111-111111111111", p.ID, "22222222-2222-4222-8222-222222222222", "")
	raw, e := s.Card(ctx, "owner", p.ID, "11111111-1111-4111-8111-111111111111")
	if e != nil || !strings.Contains(string(raw), `"title":"11111111-1111-4111-8111-111111111111"`) {
		t.Fatal(e, string(raw))
	}
	if _, e = s.Card(ctx, "foreign", p.ID, "11111111-1111-4111-8111-111111111111"); e == nil {
		t.Fatal("foreign project card")
	}
	if _, e = s.Card(ctx, "foreign", "", "11111111-1111-4111-8111-111111111111"); e == nil {
		t.Fatal("foreign account card")
	}
	if _, e = s.db.Exec(`UPDATE visual_canvas_documents SET nodes='[{"id":"33333333-3333-4333-8333-333333333333","kind":"image","asset_id":"22222222-2222-4222-8222-222222222222"}]' WHERE project_id=?`, p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,status,progress,revision,created_at,updated_at) VALUES('44444444-4444-4444-8444-444444444444','owner',?,'test','image','Test','test','{"prompt":"Original prompt","reference_asset_ids":["77777777-7777-4777-8777-777777777777"]}','completed',100,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')`, p.ID); e != nil {
		t.Fatal(e)
	}
	for i, id := range []string{"55555555-5555-4555-8555-555555555555", "66666666-6666-4666-8666-666666666666"} {
		if _, e = s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,generation_task_id,input_snapshot,is_final,created_at) VALUES(?,?,'33333333-3333-4333-8333-333333333333',?,'image','22222222-2222-4222-8222-222222222222','generated',?,'44444444-4444-4444-8444-444444444444','[]',?,'2026-01-01 00:00:00')`, id, p.ID, i+1, id, i == 1); e != nil {
			t.Fatal(e)
		}
	}
	raw, e = s.NodeOutputs(ctx, "owner", p.ID, "33333333-3333-4333-8333-333333333333", 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	var list struct {
		Items []map[string]any
		Total int
	}
	if json.Unmarshal(raw, &list) != nil || list.Total != 2 || len(list.Items) != 1 || list.Items[0]["id"] != "66666666-6666-4666-8666-666666666666" {
		t.Fatal(string(raw))
	}
	input := list.Items[0]["input_revision"].(map[string]any)
	if input["status"] != "recovered" || input["submitted_prompt"] != "Original prompt" {
		t.Fatal(input)
	}
	if _, e = s.NodeOutput(ctx, "owner", p.ID, "33333333-3333-4333-8333-333333333333", "55555555-5555-4555-8555-555555555555"); e != nil {
		t.Fatal(e)
	}
	for _, scope := range [][3]string{{"foreign", p.ID, "33333333-3333-4333-8333-333333333333"}, {"owner", p.ID, "removed"}, {"owner", "another", "33333333-3333-4333-8333-333333333333"}} {
		if _, e = s.NodeOutputs(ctx, scope[0], scope[1], scope[2], 1, 50); e == nil {
			t.Fatal("foreign/missing node read")
		}
	}
	if _, e = s.NodeOutputs(ctx, "owner", p.ID, "33333333-3333-4333-8333-333333333333", 1, 101); e == nil {
		t.Fatal("unbounded output read")
	}
	links, e := s.CreationLinks(ctx, "owner", p.ID)
	if e != nil || !strings.Contains(string(links), `"revision":0`) {
		t.Fatal(e, string(links))
	}
	scenes, e := s.PrevisScenes(ctx, "owner", p.ID)
	if e != nil || len(scenes) != 0 {
		t.Fatal(e)
	}
}
