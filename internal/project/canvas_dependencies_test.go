package project

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func dependencyCanvas(nodes, edges string) Canvas {
	return Canvas{ProjectID: "project", Nodes: json.RawMessage(nodes), Edges: json.RawMessage(edges), Categories: DefaultCategories(), Groups: json.RawMessage(`[]`), Cards: []string{}}
}
func requireCanvasCode(t *testing.T, err error, code string) {
	t.Helper()
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != code {
		t.Fatal("expected", code, "got", err)
	}
}
func TestCanvasDependenciesPreventDeletingHistoricalAndSavedInputs(t *testing.T) {
	old := dependencyCanvas(`[{"id":"a","kind":"text"},{"id":"b","kind":"video"}]`, `[]`)
	candidate := dependencyCanvas(`[{"id":"b","kind":"video"}]`, `[]`)
	for _, mode := range []string{"snapshot", "revision", "saved-version", "old-live-edge", "deleted-output", "foreign-output", "released"} {
		t.Run(mode, func(t *testing.T) {
			current, next := old, candidate
			facts := CanvasDependencies{}
			output := CanvasOutput{ID: "out", ProjectID: "project", NodeID: "b", InputSnapshot: json.RawMessage(`[]`)}
			switch mode {
			case "snapshot":
				output.InputSnapshot = json.RawMessage(`[{"node_id":"a"}]`)
			case "revision":
				output.InputRevision = json.RawMessage(`{"references":{"incoming_edges":[{"source_node_id":"a"}]}}`)
			case "saved-version":
				next.Nodes = json.RawMessage(`[{"id":"b","kind":"video","generation_draft":{"prompt_versions":[{"id":"v","references":{"incoming_edges":[{"source_node_id":"a"}]}}]}}]`)
			case "old-live-edge":
				current.Edges = json.RawMessage(`[{"source_node_id":"a","target_node_id":"b"}]`)
			case "deleted-output":
				output.NodeID = "a"
				output.InputSnapshot = json.RawMessage(`[{"node_id":"a"}]`)
			case "foreign-output":
				output.ProjectID = "other"
				output.InputSnapshot = json.RawMessage(`[{"node_id":"a"}]`)
			}
			facts.Outputs = []CanvasOutput{output}
			err := ValidateCanvasDependencies(current, next, facts)
			if mode == "released" || mode == "deleted-output" || mode == "foreign-output" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			requireCanvasCode(t, err, "node_in_use")
		})
	}
}
func TestCanvasDependenciesValidateFixedOutputsAndGenerationScope(t *testing.T) {
	current := dependencyCanvas(`[]`, `[]`)
	candidate := dependencyCanvas(`[{"id":"a","kind":"image"},{"id":"b","kind":"video","generation_task_id":"task"}]`, `[{"id":"edge","source_node_id":"a","target_node_id":"b","binding":"fixed","output_id":"out"}]`)
	facts := CanvasDependencies{Tasks: map[string]CanvasTask{"task": {ProjectID: "project", Kind: "video"}}, Outputs: []CanvasOutput{{ID: "out", ProjectID: "project", NodeID: "a"}}}
	if err := ValidateCanvasDependencies(current, candidate, facts); err != nil {
		t.Fatal(err)
	}
	facts.Outputs[0].NodeID = "different"
	requireCanvasCode(t, ValidateCanvasDependencies(current, candidate, facts), "invalid_output_reference")
	facts.Outputs[0].NodeID = "a"
	facts.Tasks["task"] = CanvasTask{ProjectID: "other", Kind: "video"}
	requireCanvasCode(t, ValidateCanvasDependencies(current, candidate, facts), "scope_mismatch")
	delete(facts.Tasks, "task")
	requireCanvasCode(t, ValidateCanvasDependencies(current, candidate, facts), "task_not_found")
}
func TestCanvasAdoptionKeepsExactHistoryButRejectsFabricatedInactiveReferences(t *testing.T) {
	current := dependencyCanvas(`[]`, `[]`)
	next := dependencyCanvas(`[{"id":"v","kind":"video","generation_draft":{"prompt_versions":[{"id":"inactive","references":{"design_references":[{"card_id":"card","card_revision":2,"asset_id":"asset"}]}}]}}]`, `[]`)
	facts := CanvasDependencies{Cards: map[string]CanvasCard{"card": {Revision: 2, Data: json.RawMessage(`{"kind":"character","adopted_asset_id":"asset"}`)}}}
	requireCanvasCode(t, ValidateCanvasDependencies(current, next, facts), "project_card_required")
	next.Cards = []string{"card"}
	if err := ValidateCanvasDependencies(current, next, facts); err != nil {
		t.Fatal(err)
	}
	card := facts.Cards["card"]
	card.Revision = 3
	facts.Cards["card"] = card
	requireCanvasCode(t, ValidateCanvasDependencies(current, next, facts), "design_card_changed")
	// A genuinely persisted immutable output tuple can be restored even after the
	// live card changed or was archived. A caller-created inactive tuple cannot.
	facts.Outputs = []CanvasOutput{{ID: "historical", ProjectID: "project", NodeID: "other", InputRevision: json.RawMessage(`{"references":{"design_references":[{"card_id":"card","card_revision":2,"asset_id":"asset"}]}}`)}}
	current.Cards = []string{"card"}
	delete(facts.Cards, "card")
	if err := ValidateCanvasDependencies(current, next, facts); err != nil {
		t.Fatal("frozen reference required a live re-adoption", err)
	}
	facts.Outputs[0].ProjectID = "foreign"
	requireCanvasCode(t, ValidateCanvasDependencies(current, next, facts), "invalid_design_card")
}
func TestPreparedMediaReplacementPreservesOutputsAndLegacyBindings(t *testing.T) {
	current := dependencyCanvas(`[{"id":"image","kind":"image","title":"Image","asset_id":"asset","design_card_id":"card","design_card_revision":2,"approved":true,"output_sequence":4,"final_output_id":"out","final_version":4}]`, `[]`)
	raw := json.RawMessage(`{"expected_revision":0,"nodes":[{"id":"image","kind":"image","title":"New","asset_id":"asset","position":{"x":0,"y":0},"output_sequence":99,"final_output_id":"forged","final_version":99}]}`)
	if _, err := DecodeCanvas(raw); err != nil {
		t.Fatal("public media structure rejected", err)
	}
	in, err := NormalizeInputVersions(raw, current)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := in.Replacement(current)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := canvasNodes(saved.Nodes)
	if err != nil {
		t.Fatal(err)
	}
	if nodeString(nodes[0], "design_card_id") != "card" || nodeString(nodes[0], "final_output_id") != "out" || string(nodes[0]["output_sequence"]) != "4" || string(nodes[0]["approved"]) != "true" {
		t.Fatal(string(saved.Nodes))
	}
	// Existing node IDs cannot be repurposed to a different media kind.
	changed := json.RawMessage(`{"expected_revision":0,"nodes":[{"id":"image","kind":"text","title":"Changed","text":"x","position":{"x":0,"y":0}}]}`)
	in, err = NormalizeInputVersions(changed, current)
	if err != nil {
		t.Fatal(err)
	}
	requireCanvasCode(t, func() error { _, err := in.Replacement(current); return err }(), "invalid_canvas")
}

func TestRestoredInputBindingsAreNotOverwrittenByLegacyOmissionFallback(t *testing.T) {
	current := dependencyCanvas(`[{"id":"v","kind":"video","title":"Video","generation_draft":{"prompt":"old","active_prompt_version_id":"v1","reference_asset_ids":["old"],"reference_subjects":{"asset:old":"Old subject"},"prompt_versions":[{"id":"v1","name":"First","prompt":"old"},{"id":"v2","name":"Second","prompt":"new","references":{"reference_asset_ids":["new"],"reference_subjects":{"asset:new":"Saved subject"},"reference_order":["asset:new"]}}]}}]`, `[]`)
	raw := json.RawMessage(`{"expected_revision":0,"nodes":[{"id":"v","kind":"video","title":"Video","position":{"x":0,"y":0},"generation_draft":{"prompt":"new","active_prompt_version_id":"v2","prompt_versions":[{"id":"v1","name":"First","prompt":"old"},{"id":"v2","name":"Second","prompt":"new"}]}}]}`)
	in, err := NormalizeInputVersions(raw, current)
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := in.Replacement(current)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := canvasNodes(replaced.Nodes)
	draft, _ := canvasAssetObject(nodes[0]["generation_draft"])
	var subjects map[string]string
	json.Unmarshal(draft["reference_subjects"], &subjects)
	if subjects["asset:new"] != "Saved subject" || len(subjects) != 1 {
		t.Fatal("restored snapshot overwritten by previous live bindings", string(draft["reference_subjects"]))
	}
}

func TestDeletedCardDetachmentChangesOnlyTypedLiveBindings(t *testing.T) {
	current := dependencyCanvas(`[]`, `[]`)
	raw := json.RawMessage(`{"expected_revision":0,"project_card_ids":["deleted","retained"],"nodes":[{"id":"image","kind":"image","title":"Image","asset_id":"asset","design_card_id":"deleted","design_card_revision":2,"position":{"x":0,"y":0}},{"id":"video","kind":"video","title":"Video","position":{"x":0,"y":0},"generation_draft":{"prompt":"deleted is prose","reference_asset_ids":["asset","asset2"],"design_references":[{"card_id":"deleted","card_revision":2,"asset_id":"asset","title":"Deleted card"},{"card_id":"retained","card_revision":3,"asset_id":"asset2","title":"Retained card"}]}}]}`)
	in, err := NormalizeInputVersions(raw, current)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(in)
	detached, err := in.DetachDeletedCanvasCards([]string{"deleted"})
	if err != nil {
		t.Fatal(err)
	}
	if len(detached.Cards) != 1 || detached.Cards[0] != "retained" {
		t.Fatal(detached.Cards)
	}
	if nodeString(detached.Nodes[0], "asset_id") != "asset" || string(detached.Nodes[0]["design_card_id"]) != "null" {
		t.Fatal(detached.Nodes[0])
	}
	draft, _ := canvasAssetObject(detached.Nodes[1]["generation_draft"])
	var refs []map[string]json.RawMessage
	if json.Unmarshal(draft["design_references"], &refs) != nil || len(refs) != 1 || string(refs[0]["title"]) != `"Retained card"` {
		t.Fatal("retained typed metadata lost", string(draft["design_references"]))
	}
	if nodeString(draft, "prompt") != "deleted is prose" {
		t.Fatal(draft)
	}
	references, err := canvasDesignReferences(detached.Nodes)
	if err != nil || len(references) != 1 {
		t.Fatal("saved live snapshots still refer to deleted card", references, err)
	}
	after, _ := json.Marshal(in)
	if string(after) != string(before) {
		t.Fatal("detachment mutated caller's old draft")
	}
}
