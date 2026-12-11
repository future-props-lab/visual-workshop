package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func canvasImage(t *testing.T, files *assets.Store, db *sql.DB, projectID, request string, linked bool) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	var body bytes.Buffer
	if err := png.Encode(&body, img); err != nil {
		t.Fatal(err)
	}
	file, err := files.UploadLibrary(context.Background(), "owner", assets.Upload{RequestID: request, Filename: "原图.png", MIME: "image/png", Data: body.Bytes(), MaxBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if linked {
		if _, err = db.Exec(`INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,display_name,revision,created_at,updated_at) VALUES(?,'owner',?,?,'原图',0,?,?)`, request, projectID, file.ID, stamp(), stamp()); err != nil {
			t.Fatal(err)
		}
	}
	return file.ID
}
func canvasMediaInput(t *testing.T, current project.Canvas, asset, kind string) project.CanvasInput {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"expected_revision": current.Revision, "nodes": []any{map[string]any{"id": "media", "kind": kind, "title": "Media", "asset_id": asset, "position": map[string]int{"x": 0, "y": 0}, "generation_draft": map[string]any{"prompt": "原始输入"}, "final_output_id": "client-forged", "output_sequence": 99, "final_version": 99}}, "edges": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	input, err := project.NormalizeInputVersions(raw, current)
	if err != nil {
		t.Fatal(err)
	}
	return input
}
func TestMediaCanvasSavePublishesOutputAndKeepsOriginalsAndCAS(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	first := canvasImage(t, files, db, p.ID, "first", true)
	second := canvasImage(t, files, db, p.ID, "second", true)
	current, _ := s.Canvas(ctx, "owner", p.ID)
	saved, err := s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, current, first, "image"), fresh)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []entityedit.Item
	json.Unmarshal(saved.Nodes, &nodes)
	output := canvasItemString(nodes[0], "final_output_id")
	if saved.Revision != 1 || output == "" || output == "client-forged" || string(nodes[0]["output_sequence"]) != "1" {
		t.Fatal("client forged server output", string(saved.Nodes))
	}
	var original string
	if err = s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id=?`, output).Scan(&original); err != nil {
		t.Fatal(err)
	}
	next := canvasMediaInput(t, saved, second, "image")
	updated, err := s.PutCanvas(ctx, "owner", p.ID, next, fresh)
	if err != nil || updated.Revision != 2 {
		t.Fatal(updated, err)
	}
	if _, err = s.PutCanvas(ctx, "owner", p.ID, next, fresh); err == nil {
		t.Fatal("stale media edit overwrote newer output")
	}
	var count, finals int
	if err = s.db.QueryRow(`SELECT count(*),SUM(is_final) FROM visual_node_outputs WHERE project_id=?`, p.ID).Scan(&count, &finals); err != nil || count != 2 || finals != 1 {
		t.Fatal(count, finals, err)
	}
	var kept string
	if err = s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id=?`, output).Scan(&kept); err != nil || kept != original {
		t.Fatal("immutable uploaded input changed", err)
	}
	if _, err = files.Describe(ctx, "owner", first); err != nil {
		t.Fatal("replacing image removed original", err)
	}
	// Old outputs remain pinned even after the live canvas chooses a later upload.
	if err = db.QueryRow(`SELECT count(*) FROM asset_reference_pins WHERE owner_user_id='owner' AND asset_id IN (?,?)`, first, second).Scan(&count); err != nil || count != 2 {
		t.Fatal("prior output lost original retention", count, err)
	}
}
func TestMediaCanvasScopeKindAndLateHistoryAreCheckedBeforeCommit(t *testing.T) {
	for _, mode := range []string{"unlinked", "wrong-kind", "late-history", "late-card-cleanup"} {
		t.Run(mode, func(t *testing.T) {
			s, files, db := fixtureAssets(t)
			p := createCanvasProject(t, s)
			ctx := context.Background()
			current, _ := s.Canvas(ctx, "owner", p.ID)
			id := canvasImage(t, files, db, p.ID, "image", mode != "unlinked")
			kind := "image"
			if mode == "wrong-kind" {
				kind = "audio"
			}
			_, err := s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, current, id, kind), func(ctx context.Context) error {
				if mode == "late-history" {
					_, err := s.db.ExecContext(ctx, `INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,status,progress,revision,created_at,updated_at) VALUES('late','owner',?,'synthetic','image','Synthetic','none','{"reference_asset_id":"late-source"}','pending',0,0,?,?)`, p.ID, stamp(), stamp())
					return err
				}
				if mode == "late-card-cleanup" {
					_, err := s.db.ExecContext(ctx, `INSERT INTO visual_card_cleanups(owner_user_id,request_id,fingerprint,deleted_card_ids,changed_cards) VALUES('owner','late','fingerprint','["deleted"]','[]')`)
					return err
				}
				return nil
			})
			if err == nil {
				t.Fatal("unsafe media replacement accepted")
			}
			after, err := s.Canvas(ctx, "owner", p.ID)
			if err != nil || after.Revision != 0 || string(after.Nodes) != "[]" {
				t.Fatal("failed edit changed canvas", after, err)
			}
			var count int
			if err = s.db.QueryRow(`SELECT count(*) FROM visual_node_outputs WHERE project_id=?`, p.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal("failed edit leaked output", count, err)
			}
		})
	}
}

func TestCanvasClearingClientAssetDoesNotEraseChosenOutput(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	id := canvasImage(t, files, db, p.ID, "image", true)
	current, _ := s.Canvas(ctx, "owner", p.ID)
	saved, err := s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, current, id, "image"), fresh)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []entityedit.Item
	json.Unmarshal(saved.Nodes, &nodes)
	output := canvasItemString(nodes[0], "final_output_id")
	cleared, err := s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, saved, "", "image"), fresh)
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(cleared.Nodes, &nodes)
	if canvasItemString(nodes[0], "asset_id") != id || canvasItemString(nodes[0], "final_output_id") != output {
		t.Fatal("client clear erased chosen history", string(cleared.Nodes))
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_node_outputs WHERE project_id=?`, p.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("clear fabricated another output", count, err)
	}
}
func TestUnavailableLegacyMediaRemainsOpaqueButNewMissingAttachmentFails(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	prior := `[{"id":"media","kind":"image","title":"Legacy","position":{"x":0,"y":0},"asset_id":"missing-original"}]`
	if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=? WHERE project_id=?`, prior, p.ID); err != nil {
		t.Fatal(err)
	}
	current, _ := s.Canvas(ctx, "owner", p.ID)
	saved, err := s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, current, "missing-original", "image"), func(context.Context) error { return nil })
	if err != nil {
		t.Fatal("opaque historical reference could not survive layout save", err)
	}
	var nodes []entityedit.Item
	json.Unmarshal(saved.Nodes, &nodes)
	if canvasItemString(nodes[0], "asset_id") != "missing-original" {
		t.Fatal("missing original reference was erased", string(saved.Nodes))
	}
	if _, err = s.PutCanvas(ctx, "owner", p.ID, canvasMediaInput(t, saved, "new-missing", "image"), func(context.Context) error { return nil }); err == nil {
		t.Fatal("new missing attachment borrowed carried permission")
	}
}

func TestPublicMediaDraftDecoderPersistsEachMediaKind(t *testing.T) {
	for _, kind := range []string{"image", "video", "audio"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture(t)
			p := createCanvasProject(t, s)
			ctx := context.Background()
			raw, err := json.Marshal(map[string]any{"expected_revision": 0, "nodes": []any{map[string]any{"id": "media", "kind": kind, "title": "Media", "position": map[string]int{"x": 0, "y": 0}, "generation_draft": map[string]string{"prompt": "保存输入而不调用模型"}}}})
			if err != nil {
				t.Fatal(err)
			}
			in, err := project.DecodeCanvas(raw)
			if err != nil {
				t.Fatal("public media body rejected", err)
			}
			saved, err := s.PutCanvas(ctx, "owner", p.ID, in, func(context.Context) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			var nodes []entityedit.Item
			json.Unmarshal(saved.Nodes, &nodes)
			var draft entityedit.Item
			json.Unmarshal(nodes[0]["generation_draft"], &draft)
			if saved.Revision != 1 || canvasItemString(draft, "prompt") != "保存输入而不调用模型" {
				t.Fatal(string(saved.Nodes))
			}
			var count int
			if err = s.db.QueryRow(`SELECT count(*) FROM visual_node_outputs WHERE project_id=?`, p.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal("draft fabricated a generated output", count, err)
			}
		})
	}
}
