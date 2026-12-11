package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestRegroupCardsLinksVariantsWithoutChangingIdentity(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	asset := canvasImage(t, files, db, p.ID, "regroup-image", false)
	mainRaw, err := s.CreateCard(ctx, "owner", p.ID, "regroup-main", cardInput(t, asset), fresh)
	if err != nil {
		t.Fatal(err)
	}
	main := dataMap(mainRaw)["id"].(string)
	variantRaw, err := s.CreateCard(ctx, "owner", p.ID, "regroup-variant", cardInput(t, asset), fresh)
	if err != nil {
		t.Fatal(err)
	}
	variant := dataMap(variantRaw)["id"].(string)
	if _, err := s.db.Exec(`UPDATE visual_asset_cards SET media_projects=json_set(media_projects,'$.unrelated','project') WHERE id=?`, variant); err != nil {
		t.Fatal(err)
	}
	regroup := CardRegroupInput{Main: main, Variants: []string{variant}, Expected: map[string]jsonio.Integer64{main: 0, variant: 0}}
	out, err := s.RegroupCards(ctx, "owner", regroup)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatal(out)
	}
	var linked map[string]any
	if err := json.Unmarshal(out[1], &linked); err != nil {
		t.Fatal(err)
	}
	if linked["id"] != variant || linked["revision"] != float64(1) || linked["parent_id"] != main || linked["parent_asset_id"] != asset {
		t.Fatal(linked)
	}
	media, _ := linked["media_projects"].(map[string]any)
	if _, ok := media["unrelated"]; ok || media[asset] != nil {
		t.Fatal(media)
	}
	var parentID, parentAsset string
	if err := s.db.QueryRow(`SELECT json_extract(data,'$.parent_id'),json_extract(data,'$.parent_asset_id') FROM visual_asset_cards WHERE id=?`, variant).Scan(&parentID, &parentAsset); err != nil || parentID != main || parentAsset != asset {
		t.Fatal(parentID, parentAsset, err)
	}
	stale := CardRegroupInput{Main: main, Variants: []string{variant}, Expected: map[string]jsonio.Integer64{main: 0, variant: 0}}
	if _, err := s.RegroupCards(ctx, "owner", stale); err == nil || faultCode(err) != "visual_card_conflict" {
		t.Fatal("stale regroup", err)
	}
	childRaw, err := s.CreateCard(ctx, "owner", p.ID, "regroup-child", cardInput(t, asset), fresh)
	if err != nil {
		t.Fatal(err)
	}
	child := dataMap(childRaw)["id"].(string)
	if _, err := s.db.Exec(`UPDATE visual_asset_cards SET data=json_set(data,'$.parent_id',?) WHERE id=?`, variant, child); err != nil {
		t.Fatal(err)
	}
	orphan := CardRegroupInput{Main: main, Variants: []string{variant}, Expected: map[string]jsonio.Integer64{main: 0, variant: 1}}
	if _, err := s.RegroupCards(ctx, "owner", orphan); err == nil || faultCode(err) != "visual_card_parent" {
		t.Fatal("orphan regroup", err)
	}
}

func TestRegroupCardsRejectsRootWithoutAdoptedImage(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	asset := canvasImage(t, files, db, p.ID, "regroup-root-image", false)
	raw, _ := json.Marshal(map[string]any{"kind": "character", "title": "无采用图", "candidate_asset_ids": []string{asset}})
	data, err := project.DecodeCardData(raw)
	if err != nil {
		t.Fatal(err)
	}
	mainRaw, err := s.CreateCard(ctx, "owner", p.ID, "regroup-bare-root", data, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	variantRaw, err := s.CreateCard(ctx, "owner", p.ID, "regroup-bare-variant", cardInput(t, asset), func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	main := dataMap(mainRaw)["id"].(string)
	variant := dataMap(variantRaw)["id"].(string)
	_, err = s.RegroupCards(ctx, "owner", CardRegroupInput{Main: main, Variants: []string{variant}, Expected: map[string]jsonio.Integer64{main: 0, variant: 0}})
	if err == nil || faultCode(err) != "visual_card_parent" {
		t.Fatal(err)
	}
}

func faultCode(err error) string {
	var problem *fault.Error
	if errors.As(err, &problem) {
		return problem.Code
	}
	return ""
}
