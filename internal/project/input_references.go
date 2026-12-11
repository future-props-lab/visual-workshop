package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

// NormalizeInputReferences consumes the provider's canonical snapshot DTO and
// its pure uniqueness/binding rules. It never resolves live upstream outputs.
func NormalizeInputReferences(raw json.RawMessage) (json.RawMessage, error) {
	normalized, err := contracts.InputReferenceSnapshot(raw)
	if err != nil {
		return nil, err
	}
	var snapshot struct {
		References []string          `json:"reference_asset_ids"`
		Audio      []string          `json:"audio_asset_ids"`
		Video      []string          `json:"video_asset_ids"`
		Order      []string          `json:"reference_order"`
		Edges      []entityedit.Item `json:"incoming_edges"`
	}
	if err = json.Unmarshal(normalized, &snapshot); err != nil {
		return nil, err
	}
	for _, items := range [][]string{snapshot.References, snapshot.Audio, snapshot.Video, snapshot.Order} {
		seen := map[string]bool{}
		for _, id := range items {
			if seen[id] {
				return nil, canvasError("invalid_input_version", "同类输入或参考顺序不能重复")
			}
			seen[id] = true
		}
	}
	edges := map[string]bool{}
	for _, edge := range snapshot.Edges {
		id := entityedit.ID(edge)
		fixed := nodeString(edge, "binding") == "fixed"
		hasOutput := len(edge["output_id"]) > 0 && string(edge["output_id"]) != "null"
		if edges[id] || fixed != hasOutput {
			return nil, canvasError("invalid_input_version", "输入引用重复或固定输出无效")
		}
		edges[id] = true
	}
	return normalized, nil
}

// CaptureInputReferences freezes the exact incoming bindings and declared input
// fields. Historical `final` edges intentionally keep following upstream until
// a paid input revision explicitly resolves them; no current output is guessed.
func CaptureInputReferences(draftRaw json.RawMessage, edges []entityedit.Item, nodeID string) (json.RawMessage, error) {
	draft, err := canvasAssetObject(draftRaw)
	if err != nil {
		return nil, err
	}
	fields, err := contracts.InputReferenceFields()
	if err != nil {
		return nil, err
	}
	value := map[string]json.RawMessage{}
	for _, field := range fields {
		if raw, ok := draft[field]; ok {
			value[field] = slices.Clone(raw)
		}
	}
	incoming := []entityedit.Item{}
	for _, edge := range edges {
		if nodeString(edge, "target_node_id") == nodeID {
			incoming = append(incoming, edge)
		}
	}
	value["incoming_edges"], err = json.Marshal(incoming)
	if err != nil {
		return nil, err
	}
	workflow, err := canvasAssetObject(draft["workflow_parameters"])
	if err != nil {
		return nil, err
	}
	subject, err := canvasAssetID(workflow["video_subject_to_replace"])
	if err != nil {
		return nil, err
	}
	value["legacy_subject"], err = json.Marshal(subject)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return NormalizeInputReferences(raw)
}
