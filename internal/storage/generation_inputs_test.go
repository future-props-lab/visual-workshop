package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func generationCanvasFixture(t *testing.T) (*Projects, string) {
	t.Helper()
	s := fixture(t)
	p := createCanvasProject(t, s)
	nodes := `[{"id":"source","kind":"image","title":"图像","position":{"x":0,"y":0},"asset_id":"legacy","final_output_id":"final"},{"id":"words","kind":"text","title":"说明","position":{"x":0,"y":0},"text":"current draft must not replace output","final_output_id":"text-output"},{"id":"target","kind":"image","title":"生成","position":{"x":0,"y":0}},{"id":"old-source","kind":"image","title":"旧图","position":{"x":0,"y":0},"asset_id":"old-image","final_output_id":"old"}]`
	edges := `[{"id":"e-final","source_node_id":"source","target_node_id":"target","binding":"final"},{"id":"e-old","source_node_id":"old-source","target_node_id":"target","binding":"fixed","output_id":"old"},{"id":"e-text","source_node_id":"words","target_node_id":"target","binding":"final"}]`
	if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=?,edges=? WHERE project_id=?`, nodes, edges, p.ID); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, node, kind, asset, text string
		version                     int
	}{{"final", "source", "image", "final-image", "", 2}, {"old", "old-source", "image", "old-image", "", 1}, {"text-output", "words", "text", "", "持久文本", 1}} {
		var asset, text any
		if row.asset != "" {
			asset = row.asset
		}
		if row.text != "" {
			text = row.text
		}
		if _, err := s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,text,source,source_key,input_snapshot,is_final,created_at) VALUES(?,?,?,?,?,?,?,'upload',?,'[]',?,?)`, row.id, p.ID, row.node, row.version, row.kind, asset, text, row.id, row.id != "old", stamp()); err != nil {
			t.Fatal(err)
		}
	}
	return s, p.ID
}
func generationRequest(t *testing.T, revision int) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"kind": "image", "model_id": "picture-model", "prompt": "主体", "size": "2048x2048", "reference_asset_ids": []string{"explicit"}, "canvas_node_id": "target", "expected_canvas_revision": revision})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestGenerationSnapshotResolvesOwnedVersionFactsWithoutWritingHistory(t *testing.T) {
	s, id := generationCanvasFixture(t)
	ctx := context.Background()
	out, err := s.SnapshotGenerationInput(ctx, "owner", id, generationRequest(t, 0), generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Prompt     string
		References []string `json:"reference_asset_ids"`
	}
	if json.Unmarshal(out.Request.Arguments, &payload) != nil || payload.Prompt != "主体\n\n【说明】\n持久文本" || strings.Join(payload.References, ",") != "explicit,final-image,old-image" {
		t.Fatal(string(out.Request.Arguments))
	}
	if len(out.Inputs) != 3 || out.Inputs[0].Version == nil || *out.Inputs[0].Version != 2 || out.Inputs[1].Version == nil || *out.Inputs[1].Version != 1 || out.Inputs[2].Text == nil || *out.Inputs[2].Text != "持久文本" {
		t.Fatal("lost input versions", out.Inputs)
	}
	var rows int
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_generation_tasks`).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("snapshot admitted generation", rows, err)
	}
	var original string
	if err = s.db.QueryRow(`SELECT text FROM visual_node_outputs WHERE id='text-output'`).Scan(&original); err != nil || original != "持久文本" {
		t.Fatal("snapshot changed history", err)
	}
	if _, err = s.SnapshotGenerationInput(ctx, "other", id, generationRequest(t, 0), generationinput.DefaultRules()); err == nil {
		t.Fatal("foreign owner read project")
	}
	if _, err = s.SnapshotGenerationInput(ctx, "owner", id, generationRequest(t, 1), generationinput.DefaultRules()); err == nil {
		t.Fatal("stale canvas accepted")
	}
}
func TestGenerationSnapshotRequiresActualProjectDesignMembershipAndCurrentCard(t *testing.T) {
	for _, state := range []string{"unlisted", "foreign", "missing", "archived", "valid", "source-card"} {
		t.Run(state, func(t *testing.T) {
			s, id := generationCanvasFixture(t)
			owner := "owner"
			data := `{"archived":false}`
			if state == "foreign" {
				owner = "other"
			}
			if state == "archived" {
				data = `{"archived":true}`
			}
			if state != "missing" {
				if _, err := s.db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,revision,data,media_projects) VALUES('design',?,0,?,'{}')`, owner, data); err != nil {
					t.Fatal(err)
				}
			}
			if state != "unlisted" {
				if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET project_card_ids='["design"]' WHERE project_id=?`, id); err != nil {
					t.Fatal(err)
				}
			}
			path := "$[2].generation_draft"
			value := `{"design_references":[{"card_id":"design","card_revision":0,"asset_id":"design-asset"}]}`
			if state == "source-card" {
				path = "$[0].design_card_id"
				value = `"design"`
			}
			if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=json_set(nodes,?,json(?)) WHERE project_id=?`, path, value, id); err != nil {
				t.Fatal(err)
			}
			_, err := s.SnapshotGenerationInput(context.Background(), "owner", id, generationRequest(t, 0), generationinput.DefaultRules())
			if state == "valid" || state == "source-card" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var problem *fault.Error
				if !errors.As(err, &problem) || problem.Code != "project_card_required" {
					t.Fatal("unverified design admitted or wrong error", err)
				}
			}
		})
	}
}
func TestGenerationSnapshotDoesNotReadForeignOutputOrSilentlyUseLiveAsset(t *testing.T) {
	s, id := generationCanvasFixture(t)
	other, err := (project.Service{Repository: s}).Create(context.Background(), "owner", "another-canvas", project.CreateInput{Title: "Other", Kind: "canvas"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE visual_node_outputs SET project_id=? WHERE id='final'`, other.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.SnapshotGenerationInput(context.Background(), "owner", id, generationRequest(t, 0), generationinput.DefaultRules())
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "upstream_output_missing" {
		t.Fatal("foreign output resolved or replaced by legacy asset", err)
	}
}

func TestSubmittedGenerationSnapshotSeparatesEditorPromptAndResolvedPayload(t *testing.T) {
	s, id := generationCanvasFixture(t)
	if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=json_set(nodes,'$[2].generation_draft',json(?)) WHERE project_id=?`, `{"prompt":"  主体  "}`, id); err != nil {
		t.Fatal(err)
	}
	out, err := s.PrepareGenerationSnapshot(context.Background(), "owner", id, generationRequest(t, 0), generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	var revision struct {
		Draft           struct{ Prompt string }
		SubmittedPrompt string           `json:"submitted_prompt"`
		Inputs          []map[string]any `json:"resolved_inputs"`
		References      struct {
			Edges []map[string]any `json:"incoming_edges"`
		}
	}
	if err = json.Unmarshal(out.InputRevision, &revision); err != nil {
		t.Fatal(err)
	}
	if revision.Draft.Prompt != "  主体  " || revision.SubmittedPrompt != "主体\n\n【说明】\n持久文本" || len(revision.Inputs) != 3 || len(revision.References.Edges) != 3 {
		t.Fatal(string(out.InputRevision))
	}
	for _, edge := range revision.References.Edges {
		if edge["binding"] != "fixed" || edge["output_id"] == "" {
			t.Fatal("lost immutable upstream output", edge)
		}
	}
	if _, err = s.PrepareGenerationSnapshot(context.Background(), "other", id, generationRequest(t, 0), generationinput.DefaultRules()); err == nil {
		t.Fatal("foreign editor input read")
	}
	if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET revision=revision+1 WHERE project_id=?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PrepareGenerationSnapshot(context.Background(), "owner", id, generationRequest(t, 0), generationinput.DefaultRules()); err == nil {
		t.Fatal("stale editor revision accepted")
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM visual_generation_tasks`).Scan(&count); err != nil || count != 0 {
		t.Fatal("read created model task", count, err)
	}
}
