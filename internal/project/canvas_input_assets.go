package project

import (
	"encoding/json"
	"slices"
)

// InputRevisionAssets retains immutable paid-input snapshots. Design references
// and resolved upstream inputs belong here even when no longer on the canvas.
func InputRevisionAssets(raw json.RawMessage) ([]string, error) {
	revision, err := canvasAssetObject(raw)
	if err != nil {
		return nil, err
	}
	refs, err := canvasAssetObject(revision["references"])
	if err != nil {
		return nil, err
	}
	values, err := canvasDirectReferences("", refs)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, asset := range values {
		ids[asset.ID] = true
	}
	for _, source := range []json.RawMessage{refs["design_references"], revision["resolved_inputs"]} {
		assets, err := canvasSnapshotAssets(source)
		if err != nil {
			return nil, err
		}
		for _, id := range assets {
			ids[id] = true
		}
	}
	return sortedCanvasAssets(ids), nil
}

// RequestCanvasAssets reads the original flat dispatched payload, not a newer
// editor draft or a reconstructed generation request.
func RequestCanvasAssets(raw json.RawMessage) ([]string, error) {
	payload, err := canvasAssetObject(raw)
	if err != nil {
		return nil, err
	}
	values, err := canvasDirectReferences("", payload)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, value := range values {
		if value.ID != "" {
			ids[value.ID] = true
		}
	}
	return sortedCanvasAssets(ids), nil
}

// SnapshotCanvasAssets reads original output/composition items, without resolving newer inputs.
func SnapshotCanvasAssets(raw json.RawMessage) ([]string, error) { return canvasSnapshotAssets(raw) }
func canvasSnapshotAssets(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []string{}, nil
	}
	var values []map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil, canvasError("invalid_canvas_asset", "原历史素材快照不是列表")
	}
	out := []string{}
	for _, value := range values {
		if value == nil {
			return nil, canvasError("invalid_canvas_asset", "原历史素材快照记录无效")
		}
		id, err := canvasAssetID(value["asset_id"])
		if err != nil {
			return nil, err
		}
		if id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}
func sortedCanvasAssets(ids map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
