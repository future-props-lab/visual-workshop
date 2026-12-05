package storage

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestAssetCardLinksOnlyExplicitOwnedCardAndCanvasAssociations(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p := createCanvasProject(t, s)
	foreign, e := s.Create(ctx, "other", "foreign-card-project", project.CreateInput{Title: "Foreign", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range []struct{ id, owner, project, data string }{
		{"card-b", "owner", p.ID, `{"adopted_asset_id":"asset-direct","title":"same-name"}`},
		{"card-a", "owner", p.ID, `{"adopted_asset_id":"asset-direct"}`},
		{"card-c", "owner", p.ID, `{"title":"asset-missing"}`},
		{"foreign-card", "other", foreign.ID, `{"adopted_asset_id":"asset-direct"}`},
	} {
		if _, e = s.db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects)VALUES(?,?,?,0,?,'{}')`, c.id, c.owner, c.project, c.data); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.db.Exec(`UPDATE visual_canvas_documents SET nodes=? WHERE project_id=?`, `[{"asset_id":"asset-node","design_card_id":"card-c","generation_draft":{"design_references":[{"asset_id":"asset-ref","card_id":"card-b"},{"asset_id":"asset-ref","card_id":"foreign-card"},{"asset_id":"asset-missing","card_id":"deleted-card"}]}}]`, p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec(`UPDATE visual_canvas_documents SET nodes=? WHERE project_id=?`, `[{"asset_id":"asset-missing","design_card_id":"card-a"}]`, foreign.ID); e != nil {
		t.Fatal(e)
	}
	out, e := s.AssetCardLinks(ctx, "owner", []string{"asset-ref", "asset-direct", "asset-direct", "asset-node", "asset-missing"})
	if e != nil {
		t.Fatal(e)
	}
	want := project.AssetCardLinks{Items: []project.AssetCardLink{{AssetID: "asset-direct", CardIDs: []string{"card-a", "card-b"}}, {AssetID: "asset-missing", CardIDs: []string{}}, {AssetID: "asset-node", CardIDs: []string{"card-c"}}, {AssetID: "asset-ref", CardIDs: []string{"card-b"}}}}
	if !reflect.DeepEqual(out, want) {
		raw, _ := json.Marshal(out)
		t.Fatal(string(raw))
	}
	other, e := s.AssetCardLinks(ctx, "other", []string{"asset-direct", "asset-ref"})
	if e != nil || len(other.Items[0].CardIDs) != 1 || other.Items[0].CardIDs[0] != "foreign-card" || len(other.Items[1].CardIDs) != 0 {
		t.Fatal(other, e)
	}
	for _, ids := range [][]string{nil, make([]string, 501)} {
		if _, e = s.AssetCardLinks(ctx, "owner", ids); e == nil {
			t.Fatal("invalid count")
		}
	}
}
