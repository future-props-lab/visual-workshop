package storage

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func cardInput(t *testing.T, asset string) project.CardData {
	t.Helper()
	body := map[string]any{"kind": "character", "title": "人物参考", "adopted_asset_id": asset, "candidate_asset_ids": []string{asset}}
	raw, _ := json.Marshal(body)
	out, err := project.DecodeCardData(raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestCreateCardRetainsExactImageIsIdempotentAndRejectsForeignOrRevokedWrites(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	asset := canvasImage(t, files, db, p.ID, "card-image", false)
	input := cardInput(t, asset)
	raw, err := s.CreateCard(ctx, "owner", p.ID, "one-card", input, fresh)
	if err != nil {
		t.Fatal(err)
	}
	card := dataMap(raw)
	id := card["id"].(string)
	replay, err := s.CreateCard(ctx, "owner", p.ID, "one-card", input, fresh)
	if err != nil || string(raw) != string(replay) {
		t.Fatal("replay", err)
	}
	if _, err = s.CreateCard(ctx, "foreign", p.ID, "foreign-card", input, fresh); err == nil {
		t.Fatal("foreign project accepted")
	}
	changed := input
	changed.Title = "changed"
	if _, err = s.CreateCard(ctx, "owner", p.ID, "one-card", changed, fresh); err == nil {
		t.Fatal("reused operation accepted changed body")
	}
	input.Kind = "scene"
	input.Voice = &asset
	if _, err = s.CreateCard(ctx, "owner", p.ID, "wrong-media", input, fresh); err == nil {
		t.Fatal("image accepted as voice")
	}
	input = cardInput(t, asset)
	calls := 0
	if _, err = s.CreateCard(ctx, "owner", p.ID, "late-revocation", input, func(context.Context) error {
		calls++
		if calls > 1 {
			return errors.New("revoked")
		}
		return nil
	}); err == nil {
		t.Fatal("late revocation accepted")
	}
	var pins, count, tasks int
	if err = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card' AND s.resource_id=? AND p.asset_id=?`, id, asset).Scan(&pins); err != nil || pins != 1 {
		t.Fatal("card pin", pins, err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_asset_cards`).Scan(&count); err != nil || count != 1 {
		t.Fatal("leaked card", count, err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_generation_tasks`).Scan(&tasks); err != nil || tasks != 0 {
		t.Fatal("unexpected generation", tasks, err)
	}
}
func TestStoryboardWritesEnforceCASProjectCardsAndNodeKinds(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	asset := canvasImage(t, files, db, p.ID, "card", true)
	raw, err := s.CreateCard(ctx, "owner", p.ID, "card", cardInput(t, asset), fresh)
	if err != nil {
		t.Fatal(err)
	}
	cardID := dataMap(raw)["id"].(string)
	current, _ := s.Canvas(ctx, "owner", p.ID)
	in := canvasMediaInput(t, current, asset, "image")
	in.Cards = []string{cardID}
	encoded, _ := json.Marshal(in)
	in, err = project.DecodeCanvas(encoded)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.PutCanvas(ctx, "owner", p.ID, in, fresh)
	if err != nil {
		t.Fatal(err)
	}
	_ = saved
	node := "media"
	shot := project.StoryboardShot{ID: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Title: "镜头", ImageNode: &node, OriginNode: &node, CardIDs: []string{cardID}}
	input := project.StoryboardInput{Expected: jsonio.Integer64(0), Shots: []project.StoryboardShot{shot}}
	if _, err = s.PutStoryboard(ctx, "owner", p.ID, input, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PutStoryboard(ctx, "owner", p.ID, input, fresh); err == nil {
		t.Fatal("stale storyboard overwrite")
	}
	if _, err = s.PutStoryboard(ctx, "foreign", p.ID, input, fresh); err == nil {
		t.Fatal("cross-account write")
	}
	input.Expected = 1
	input.Shots[0].VideoNode = &node
	if _, err = s.PutStoryboard(ctx, "owner", p.ID, input, fresh); err == nil {
		t.Fatal("wrong node kind accepted")
	}
	input.Shots[0].VideoNode = nil
	input.Shots[0].CardIDs = []string{"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}
	if _, err = s.PutStoryboard(ctx, "owner", p.ID, input, fresh); err == nil {
		t.Fatal("foreign/unselected card accepted")
	}
	input.Shots[0].CardIDs = []string{cardID}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := s.PutStoryboard(ctx, "owner", p.ID, input, fresh); results <- err })
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatal("concurrent writers", success)
	}
}
