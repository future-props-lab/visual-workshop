package storage

import (
	"context"
	"errors"
	"testing"

	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func referenceFixture(t *testing.T) (ReferenceImages, *Projects, *ProjectFiles, string, []byte) {
	t.Helper()
	files, projectID, data := projectFilesFixture(t)
	return ReferenceImages{Projects: files.Projects, Originals: files.Originals}, files.Projects, files, projectID, data
}

func uploadProjectImage(t *testing.T, files *ProjectFiles, projectID, request string, data []byte) string {
	t.Helper()
	file, err := files.UploadProject(context.Background(), "owner", projectID, projectInput(data, request), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	return file.ID
}

func cardOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	raw, ok := out["card"].(json.RawMessage)
	if !ok {
		t.Fatalf("card is %T", out["card"])
	}
	var card map[string]any
	if err := json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	return card
}

func projectRevision(t *testing.T, projects *Projects, projectID string) int64 {
	t.Helper()
	canvas, err := projects.Canvas(context.Background(), "owner", projectID)
	if err != nil {
		t.Fatal(err)
	}
	return canvas.Revision
}

func TestReferenceImageRegistersReusesAndReplays(t *testing.T) {
	refs, projects, files, projectID, data := referenceFixture(t)
	ctx := context.Background()
	image := uploadProjectImage(t, files, projectID, "reference-image", data)
	expected := projectRevision(t, projects, projectID)
	input := ReferenceImageInput{RequestID: "first-reference", Expected: &expected, AssetID: image, Kind: "character", Title: "主角"}
	out, err := refs.Register(ctx, "owner", projectID, input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	card := cardOf(t, out)
	cardID, _ := card["id"].(string)
	if cardID == "" || out["reused"] != false || out["revision"] != expected+1 {
		t.Fatal(out)
	}
	cards, _ := out["project_card_ids"].([]string)
	if len(cards) != 1 || cards[0] != cardID {
		t.Fatal(out["project_card_ids"])
	}
	replay, err := refs.Register(ctx, "owner", projectID, input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if cardOf(t, replay)["id"] != cardID || replay["reused"] != false || replay["revision"] != expected+1 {
		t.Fatal(replay)
	}
	next := expected + 1
	again := ReferenceImageInput{RequestID: "second-reference", Expected: &next, AssetID: image, Kind: "character", Title: "主角"}
	reused, err := refs.Register(ctx, "owner", projectID, again, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if reused["reused"] != true || cardOf(t, reused)["id"] != cardID || reused["revision"] != expected+1 {
		t.Fatal(reused)
	}
	var count int
	if err := projects.db.QueryRow(`SELECT count(*) FROM visual_asset_cards WHERE owner_user_id='owner'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestReferenceImageMatchesEquivalentContent(t *testing.T) {
	refs, projects, files, projectID, data := referenceFixture(t)
	ctx := context.Background()
	first := uploadProjectImage(t, files, projectID, "same-content-1", data)
	expected := projectRevision(t, projects, projectID)
	out, err := refs.Register(ctx, "owner", projectID, ReferenceImageInput{RequestID: "content-first", Expected: &expected, AssetID: first, Kind: "scene", Title: "街道"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	second := uploadProjectImage(t, files, projectID, "same-content-2", data)
	if second == first {
		t.Fatal("expected a distinct asset id")
	}
	next := expected + 1
	reused, err := refs.Register(ctx, "owner", projectID, ReferenceImageInput{RequestID: "content-second", Expected: &next, AssetID: second, Kind: "scene", Title: "街道"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if reused["reused"] != true || cardOf(t, reused)["id"] != cardOf(t, out)["id"] {
		t.Fatal(reused)
	}
	choice := "00000000-0000-4000-8000-000000000000"
	if _, err := refs.Register(ctx, "owner", projectID, ReferenceImageInput{RequestID: "content-choice", Expected: &next, AssetID: second, Kind: "scene", Title: "街道", ReuseCard: &choice}, projectFresh); err == nil {
		t.Fatal("invalid reuse card accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "reference_image_choice_invalid" {
			t.Fatal(err)
		}
	}
}

func TestReferenceImageRejectsStaleRevisionAndForeignAssets(t *testing.T) {
	refs, projects, files, projectID, data := referenceFixture(t)
	ctx := context.Background()
	image := uploadProjectImage(t, files, projectID, "stale-image", data)
	stale := int64(99)
	if _, err := refs.Register(ctx, "owner", projectID, ReferenceImageInput{RequestID: "stale", Expected: &stale, AssetID: image, Kind: "prop", Title: "道具"}, projectFresh); err == nil {
		t.Fatal("stale revision accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "canvas_revision_conflict" || len(problem.Current) == 0 {
			t.Fatal(err)
		}
	}
	other, err := projects.Create(ctx, "owner", "other-project", project.CreateInput{Title: "其他", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	foreign := uploadProjectImage(t, files, other.ID, "foreign-image", data)
	expected := projectRevision(t, projects, projectID)
	if _, err := refs.Register(ctx, "owner", projectID, ReferenceImageInput{RequestID: "foreign", Expected: &expected, AssetID: foreign, Kind: "prop", Title: "道具"}, projectFresh); err == nil {
		t.Fatal("foreign asset accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "reference_image_project_scope" {
			t.Fatal(err)
		}
	}
}

func TestReferenceImageReplayRejectsRemovedCard(t *testing.T) {
	refs, projects, files, projectID, data := referenceFixture(t)
	ctx := context.Background()
	image := uploadProjectImage(t, files, projectID, "archived-image", data)
	expected := projectRevision(t, projects, projectID)
	input := ReferenceImageInput{RequestID: "archived", Expected: &expected, AssetID: image, Kind: "character", Title: "主角"}
	out, err := refs.Register(ctx, "owner", projectID, input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	cardID := cardOf(t, out)["id"].(string)
	if _, err := projects.db.Exec(`UPDATE visual_asset_cards SET data=json_set(data,'$.archived',json('true')) WHERE id=?`, cardID); err != nil {
		t.Fatal(err)
	}
	if _, err := refs.Register(ctx, "owner", projectID, input, projectFresh); err == nil {
		t.Fatal("archived card replay accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "reference_image_removed" {
			t.Fatal(err)
		}
	}
}
