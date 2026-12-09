package project

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestCopyTitleKeepsSuffixWithinLimit(t *testing.T) {
	if got := CopyTitle("红莉栖｜回家后的拥抱"); got != "红莉栖｜回家后的拥抱（副本）" {
		t.Fatal(got)
	}
	long := ""
	for range 200 {
		long += "画"
	}
	got := []rune(CopyTitle(long))
	if len(got) != 120 || string(got[len(got)-len([]rune(copySuffix)):]) != copySuffix {
		t.Fatal(len(got))
	}
}

func TestDesignCanvasClearsResultsAndKeepsInputs(t *testing.T) {
	nodes := json.RawMessage(`[
		{"id":"input","kind":"image","asset_id":"a1","approved":true,"final_output_id":"o1","final_version":3,"output_sequence":2},
		{"id":"made","kind":"image","asset_id":"result","generation_task_id":"t1","generation_batch_id":"b1","generation_draft":{"model_id":"m","reference_asset_ids":["a2"]}}
	]`)
	edges := json.RawMessage(`[{"id":"e1","from_node_id":"input","to_node_id":"made","binding":"fixed","output_id":"o1"}]`)
	out, err := DesignCanvas(nodes, edges, map[string]bool{}, map[string]bool{"result": true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Assets, []string{"a1", "a2"}) {
		t.Fatal(out.Assets)
	}
	var parsed []map[string]any
	if err := json.Unmarshal(out.Nodes, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed[0]["approved"] != false || parsed[0]["final_output_id"] != nil || parsed[0]["asset_id"] != "a1" {
		t.Fatal(parsed[0])
	}
	if parsed[1]["asset_id"] != nil || parsed[1]["generation_task_id"] != nil || parsed[1]["generation_batch_id"] != nil {
		t.Fatal(parsed[1])
	}
	var edgeList []map[string]any
	json.Unmarshal(out.Edges, &edgeList)
	if edgeList[0]["binding"] != "final" || edgeList[0]["output_id"] != nil {
		t.Fatal(edgeList[0])
	}
	if len(out.Warnings) != 1 || out.Warnings[0].Code != "design_bindings_follow_nodes" {
		t.Fatal(out.Warnings)
	}
}

func TestDesignCanvasFollowsDraftIncomingEdges(t *testing.T) {
	nodes := json.RawMessage(`[{"id":"n","kind":"image","generation_draft":{"incoming_edges":[{"id":"e","binding":"fixed","output_id":"o"}]}}]`)
	out, err := DesignCanvas(nodes, json.RawMessage(`[]`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed []map[string]any
	json.Unmarshal(out.Nodes, &parsed)
	edges := parsed[0]["generation_draft"].(map[string]any)["incoming_edges"].([]any)
	edge := edges[0].(map[string]any)
	if edge["binding"] != "final" || edge["output_id"] != nil {
		t.Fatal(edge)
	}
	if len(out.Warnings) != 1 {
		t.Fatal(out.Warnings)
	}
}

func TestRemapCanvasAssetsRewritesEveryInputReference(t *testing.T) {
	nodes := json.RawMessage(`[{"id":"n","kind":"image","asset_id":"old","generation_draft":{
		"reference_asset_id":"old","reference_asset_ids":["old"],
		"design_references":[{"asset_id":"old"}],
		"reference_subjects":{"asset:old":"x","style":"y"},
		"reference_order":["asset:old","style"],
		"prompt_reference_names":{"old":"名字"},
		"prompt_versions":[{"references":{"reference_asset_ids":["old"]}}]
	}}]`)
	out, _, err := RemapCanvasAssets(nodes, json.RawMessage(`[]`), map[string]string{"old": "new"})
	if err != nil {
		t.Fatal(err)
	}
	var parsed []map[string]any
	json.Unmarshal(out, &parsed)
	draft := parsed[0]["generation_draft"].(map[string]any)
	if parsed[0]["asset_id"] != "new" || draft["reference_asset_id"] != "new" {
		t.Fatal(parsed[0])
	}
	if !slices.Equal(draft["reference_asset_ids"].([]any), []any{"new"}) {
		t.Fatal(draft["reference_asset_ids"])
	}
	if draft["design_references"].([]any)[0].(map[string]any)["asset_id"] != "new" {
		t.Fatal(draft["design_references"])
	}
	if _, ok := draft["reference_subjects"].(map[string]any)["asset:new"]; !ok {
		t.Fatal(draft["reference_subjects"])
	}
	if !slices.Equal(draft["reference_order"].([]any), []any{"asset:new", "style"}) {
		t.Fatal(draft["reference_order"])
	}
	if draft["prompt_reference_names"].(map[string]any)["new"] != "名字" {
		t.Fatal(draft["prompt_reference_names"])
	}
	version := draft["prompt_versions"].([]any)[0].(map[string]any)["references"].(map[string]any)
	if !slices.Equal(version["reference_asset_ids"].([]any), []any{"new"}) {
		t.Fatal(version)
	}
}

func TestSceneAndAcceptanceRemap(t *testing.T) {
	document := json.RawMessage(`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/old.glb","id":"project-model-old"}}]}`)
	if ids := SceneAssets(document); !slices.Equal(ids, []string{"old"}) {
		t.Fatal(ids)
	}
	remapped := RemapSceneModels(document, map[string]string{"old": "new"})
	var scene map[string]any
	json.Unmarshal(remapped, &scene)
	model := scene["objects"].([]any)[0].(map[string]any)["asset"].(map[string]any)
	if model["path"] != "assets/project-models/new.glb" || model["id"] != "project-model-new" {
		t.Fatal(model)
	}
	standard := json.RawMessage(`{"criteria":[{"reference_asset_ids":["old"]}],"node_ids":["n"]}`)
	if ids := AcceptanceAssets(standard); !slices.Equal(ids, []string{"old"}) {
		t.Fatal(ids)
	}
	var acceptance map[string]any
	json.Unmarshal(RemapAcceptanceDocument(standard, map[string]string{"old": "new"}), &acceptance)
	criteria := acceptance["criteria"].([]any)[0].(map[string]any)["reference_asset_ids"].([]any)
	if !slices.Equal(criteria, []any{"new"}) {
		t.Fatal(criteria)
	}
}

func TestScriptAndStoryboardRemap(t *testing.T) {
	episodes := json.RawMessage(`{"episodes":[{"scenes":[{"shots":[{"setting_ids":["s1"],"blocks":[{"speaker_setting_id":"s1","mentions":[{"setting_id":"s1"}]}]}]}]}]}`)
	var script map[string]any
	json.Unmarshal(RemapScriptSettings(episodes, map[string]string{"s1": "s2"}), &script)
	shot := script["episodes"].([]any)[0].(map[string]any)["scenes"].([]any)[0].(map[string]any)["shots"].([]any)[0].(map[string]any)
	if !slices.Equal(shot["setting_ids"].([]any), []any{"s2"}) {
		t.Fatal(shot["setting_ids"])
	}
	block := shot["blocks"].([]any)[0].(map[string]any)
	if block["speaker_setting_id"] != "s2" || block["mentions"].([]any)[0].(map[string]any)["setting_id"] != "s2" {
		t.Fatal(block)
	}
	shots := json.RawMessage(`[{"previs":{"scene_id":"scene1","stage_revision":4}}]`)
	var storyboard []map[string]any
	json.Unmarshal(RemapStoryboard(shots, map[string]string{"scene1": "scene2"}), &storyboard)
	previs := storyboard[0]["previs"].(map[string]any)
	if previs["scene_id"] != "scene2" || previs["stage_revision"] != float64(0) {
		t.Fatal(previs)
	}
}
