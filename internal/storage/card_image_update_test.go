package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestCardImageAdoptionPreservesHistoryPinsCASAndOwnership(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	a := canvasImage(t, files, db, p.ID, "old-card", true)
	b := canvasImage(t, files, db, p.ID, "new-card", false)
	input := cardInput(t, a)
	raw, err := s.CreateCard(ctx, "owner", p.ID, "original", input, fresh)
	if err != nil {
		t.Fatal(err)
	}
	id := dataMap(raw)["id"].(string)
	current, _ := s.Canvas(ctx, "owner", p.ID)
	canvas := canvasMediaInput(t, current, a, "image")
	canvas.Cards = []string{id}
	encoded, _ := json.Marshal(canvas)
	canvas, err = project.DecodeCanvas(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PutCanvas(ctx, "owner", p.ID, canvas, fresh); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Canvas(ctx, "owner", p.ID)
	update := project.CardImageUpdate{Expected: 0, Data: input}
	update.Data.CandidateAssets = []string{a, b}
	update.Data.Adopted = &b
	if _, err = s.PutCardImages(ctx, "foreign", p.ID, id, update, fresh); err == nil {
		t.Fatal("foreign update accepted")
	}
	if _, err = s.PutCardImages(ctx, "owner", p.ID, id, update, func(context.Context) error { return errors.New("revoked") }); err == nil {
		t.Fatal("revoked update accepted")
	}
	bad := update
	bad.Data.Kind = "scene"
	if _, err = s.PutCardImages(ctx, "owner", p.ID, id, bad, fresh); err == nil {
		t.Fatal("kind mutation accepted")
	}
	bad = update
	bad.Data.CandidateAssets = []string{b}
	if _, err = s.PutCardImages(ctx, "owner", p.ID, id, bad, fresh); err == nil {
		t.Fatal("old image discarded")
	}
	raw, err = s.PutCardImages(ctx, "owner", p.ID, id, update, fresh)
	if err != nil {
		t.Fatal(err)
	}
	saved := dataMap(raw)
	if saved["adopted_asset_id"] != b || saved["revision"] != float64(1) {
		t.Fatal(string(raw))
	}
	if _, err = s.PutCardImages(ctx, "owner", p.ID, id, update, fresh); err == nil {
		t.Fatal("stale update accepted")
	}
	after, _ := s.Canvas(ctx, "owner", p.ID)
	if before.Revision != after.Revision || string(before.Nodes) != string(after.Nodes) {
		t.Fatal("card update rewrote canvas/history")
	}
	var pins int
	if err = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card' AND s.resource_id=?`, id).Scan(&pins); err != nil || pins != 2 {
		t.Fatal("pins", pins, err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_generation_tasks`).Scan(&count); err != nil || count != 0 {
		t.Fatal("unexpected tasks", count, err)
	}
}
