package storage

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestArchiveCardsAtomicCASOwnershipAndRetainedMedia(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	a := canvasImage(t, files, db, p.ID, "card", false)
	ids := []string{}
	for _, op := range []string{"one", "two"} {
		r, e := s.CreateCard(ctx, "owner", p.ID, op, cardInput(t, a), fresh)
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, dataMap(r)["id"].(string))
	}
	in := project.CardArchiveInput{Archived: true, Expected: map[string]jsonio.Integer64{ids[0]: 0, ids[1]: 1}}
	if _, err := s.ArchiveCards(ctx, "owner", in, fresh); err == nil {
		t.Fatal("stale batch accepted")
	}
	in.Expected[ids[1]] = 0
	if _, err := s.ArchiveCards(ctx, "foreign", in, fresh); err == nil {
		t.Fatal("foreign accepted")
	}
	raw, err := s.ArchiveCards(ctx, "owner", in, fresh)
	if err != nil {
		t.Fatal(err)
	}
	var cards []map[string]any
	if json.Unmarshal(raw, &cards) != nil || len(cards) != 2 {
		t.Fatal(string(raw))
	}
	for _, c := range cards {
		if c["archived"] != true || c["adopted_asset_id"] != a || c["revision"] != float64(1) {
			t.Fatal(c)
		}
	}
	var pins int
	if err = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card'`).Scan(&pins); err != nil || pins != 2 {
		t.Fatal("media pins changed", pins, err)
	}
}
