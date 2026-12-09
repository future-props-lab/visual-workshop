package storage

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestOrganizeCardsPreservesIDsImagesReferencesAndRejectsStaleOrLossyPlans(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	a := canvasImage(t, files, db, p.ID, "original", true)
	b := canvasImage(t, files, db, p.ID, "version", false)
	raw, e := s.CreateCard(ctx, "owner", p.ID, "main", cardInput(t, a), fresh)
	if e != nil {
		t.Fatal(e)
	}
	main := dataMap(raw)["id"].(string)
	raw, e = s.CreateCard(ctx, "owner", p.ID, "copy", cardInput(t, b), fresh)
	if e != nil {
		t.Fatal(e)
	}
	copyID := dataMap(raw)["id"].(string)
	before, _ := organizationRows(ctx, s.db, "owner")
	canvas, _ := s.Canvas(ctx, "owner", p.ID)
	plan := CardOrganizationPlan{Schema: 1, Expected: map[string]int64{main: 0, copyID: 0}, Changes: []CardOrganizationChange{{ID: main, Expected: 0, Title: "人物参考", Candidates: []string{a, b}}, {ID: copyID, Expected: 0, Title: "人物参考", Candidates: []string{b}, Archived: true}}}
	plan.Merges = append(plan.Merges, struct {
		From   string `json:"from"`
		Into   string `json:"into"`
		Reason string `json:"reason"`
	}{copyID, main, "same costume, redraw"})
	bad := plan
	bad.Changes = append([]CardOrganizationChange{}, plan.Changes...)
	bad.Changes[0].Candidates = []string{a}
	if e = s.OrganizeCards(ctx, "owner", bad); e == nil {
		t.Fatal("lossy merge accepted")
	}
	if e = s.OrganizeCards(ctx, "foreign", plan); e == nil {
		t.Fatal("foreign plan accepted")
	}
	unchanged, _ := organizationRows(ctx, s.db, "owner")
	if !reflect.DeepEqual(before, unchanged) {
		t.Fatal("rejected plan changed cards")
	}
	if e = s.OrganizeCards(ctx, "owner", plan); e != nil {
		t.Fatal(e)
	}
	after, _ := organizationRows(ctx, s.db, "owner")
	if len(after) != 2 || !after[copyID].data.Archived || after[main].data.Archived || len(after[main].data.CandidateAssets) != 2 || !reflect.DeepEqual(before[copyID].data.Adopted, after[copyID].data.Adopted) {
		t.Fatal("identities/media lost")
	}
	afterCanvas, _ := s.Canvas(ctx, "owner", p.ID)
	if !reflect.DeepEqual(canvas, afterCanvas) {
		t.Fatal("project changed")
	}
	var pins int
	if e = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card' AND s.resource_id=? AND p.asset_id=?`, main, b).Scan(&pins); e != nil || pins < 1 {
		t.Fatal("merged image not retained", pins, e)
	}
	if e = s.OrganizeCards(ctx, "owner", plan); e == nil {
		t.Fatal("stale plan accepted")
	}
	current, _ := organizationRows(ctx, s.db, "owner")
	if !reflect.DeepEqual(current, after) {
		t.Fatal("stale plan changed data")
	}
	raw, e = s.CreateCard(ctx, "owner", p.ID, "variant", cardInput(t, a), fresh)
	if e != nil {
		t.Fatal(e)
	}
	child := dataMap(raw)["id"].(string)
	rows, _ := organizationRows(ctx, s.db, "owner")
	flat := CardOrganizationPlan{Schema: 1, Expected: map[string]int64{}, Changes: []CardOrganizationChange{{ID: child, Expected: 0, Title: "换装", Candidates: []string{a}, Parent: &main, ParentAsset: &a}}}
	for id, r := range rows {
		flat.Expected[id] = r.revision
	}
	if e = s.OrganizeCards(ctx, "owner", flat); e != nil {
		t.Fatal(e)
	}
	rows, _ = organizationRows(ctx, s.db, "owner")
	if rows[child].data.Parent == nil || *rows[child].data.Parent != main {
		t.Fatal("variant not attached")
	}
	flat.Expected[child]++
	flat.Changes[0].Expected = 1
	flat.Changes[0].Parent = &copyID
	flat.Changes[0].ParentAsset = &b
	if e = s.OrganizeCards(ctx, "owner", flat); e == nil {
		t.Fatal("archived parent accepted")
	}
}

func TestOrganizeLegacyCardVerifiesOriginalProjectionAndKeepsSavedRevision(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	a := canvasImage(t, files, db, p.ID, "legacy", true)
	b := canvasImage(t, files, db, p.ID, "new-version", false)
	id := "772abfd2-9a95-4bb0-929b-7248ed9ccb43"
	data := cardInput(t, a)
	raw, _ := json.Marshal(data)
	media, _ := json.Marshal(map[string]any{a: nil})
	if _, e := s.db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,'owner',NULL,7,?,?)`, id, string(raw), string(media)); e != nil {
		t.Fatal(e)
	}
	plan := CardOrganizationPlan{Schema: 1, Expected: map[string]int64{id: 7}, Changes: []CardOrganizationChange{{ID: id, Expected: 7, Title: data.Title, Candidates: []string{a, b}}}}
	if e := s.OrganizeCards(ctx, "owner", plan); e != nil {
		t.Fatal(e)
	}
	rows, _ := organizationRows(ctx, s.db, "owner")
	if rows[id].revision != 8 || rows[id].data.Adopted == nil || *rows[id].data.Adopted != a {
		t.Fatal("legacy identity/revision lost")
	}
	var rev int64
	if e := db.QueryRow(`SELECT resource_revision FROM asset_reference_sets WHERE service_id='visual' AND resource_kind='card' AND resource_id=?`, id).Scan(&rev); e != nil || rev != 8 {
		t.Fatal("legacy projection not verified", rev, e)
	}
}
