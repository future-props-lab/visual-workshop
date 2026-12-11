package project

import (
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

// Omitted live binding fields are a legacy-client signal, not an instruction to
// erase them. Explicit null/empty still participates in current validation.
func preserveCanvasBindings(node, previous, supplied entityedit.Item) error {
	kind := nodeString(node, "kind")
	if kind == "image" && nodeString(node, "asset_id") == nodeString(previous, "asset_id") {
		if _, present := supplied["design_card_id"]; !present {
			for _, key := range []string{"design_card_id", "design_card_revision"} {
				if raw, ok := previous[key]; ok {
					node[key] = append(json.RawMessage{}, raw...)
				}
			}
		}
	}
	if kind != "video" || !inputReferencesPresent(node["generation_draft"]) {
		return nil
	}
	draft, err := canvasAssetObject(node["generation_draft"])
	if err != nil {
		return err
	}
	prior, err := canvasAssetObject(previous["generation_draft"])
	if err != nil {
		return err
	}
	incoming, err := canvasAssetObject(supplied["generation_draft"])
	if err != nil {
		return err
	}
	for _, key := range []string{"reference_subjects", "reference_order"} {
		if _, present := incoming[key]; !present {
			if raw, ok := prior[key]; ok {
				draft[key] = append(json.RawMessage{}, raw...)
			} else {
				draft[key] = json.RawMessage(`null`)
			}
		}
	}
	if _, present := incoming["design_references"]; !present {
		var references []entityedit.Item
		if inputReferencesPresent(prior["design_references"]) && json.Unmarshal(prior["design_references"], &references) != nil {
			return canvasError("invalid_canvas", "原设定引用无效")
		}
		var ids []string
		if json.Unmarshal(draft["reference_asset_ids"], &ids) != nil {
			return canvasError("invalid_canvas", "参考素材列表无效")
		}
		retained := map[string]bool{}
		for _, id := range ids {
			retained[id] = true
		}
		kept := []entityedit.Item{}
		for _, reference := range references {
			if retained[nodeString(reference, "asset_id")] {
				kept = append(kept, reference)
			}
		}
		setNode(draft, "design_references", kept)
	}
	setNode(node, "generation_draft", draft)
	return nil
}
