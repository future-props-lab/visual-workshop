package project

import (
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

// DetachDeletedCanvasCards removes only typed live bindings. Immutable outputs,
// paid task inputs, prose and asset IDs are deliberately not rewritten.
func (in CanvasInput) DetachDeletedCanvasCards(deleted []string) (CanvasInput, error) {
	if len(deleted) == 0 {
		return in, nil
	}
	removed := map[string]bool{}
	for _, id := range deleted {
		removed[id] = true
	}
	in.Nodes = entityedit.Clone(in.Nodes)
	supplied := map[string]map[string]json.RawMessage{}
	for id, node := range in.supplied {
		supplied[id] = entityedit.Clone([]entityedit.Item{node})[0]
	}
	in.supplied = supplied
	if in.Cards != nil {
		cards := []string{}
		for _, id := range in.Cards {
			if !removed[id] {
				cards = append(cards, id)
			}
		}
		in.Cards = cards
	}
	for _, node := range in.Nodes {
		id, kind := entityedit.ID(node), nodeString(node, "kind")
		if in.supplied[id] == nil {
			in.supplied[id] = map[string]json.RawMessage{}
		}
		if kind == "image" && removed[nodeString(node, "design_card_id")] {
			for _, key := range []string{"design_card_id", "design_card_revision"} {
				node[key] = json.RawMessage(`null`)
				in.supplied[id][key] = json.RawMessage(`null`)
			}
		}
		if kind == "text" || !inputReferencesPresent(node["generation_draft"]) {
			continue
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil {
			return in, err
		}
		detach := func(value map[string]json.RawMessage) error {
			if _, exists := value["design_references"]; !exists {
				return nil
			}
			var refs []entityedit.Item
			if json.Unmarshal(value["design_references"], &refs) != nil {
				return canvasError("invalid_canvas", "原设定引用无效")
			}
			kept := []entityedit.Item{}
			for _, ref := range refs {
				if !removed[nodeString(ref, "card_id")] {
					kept = append(kept, ref)
				}
			}
			setNode(value, "design_references", kept)
			return nil
		}
		if err := detach(draft); err != nil {
			return in, err
		}
		versions, err := inputPromptVersions(draft["prompt_versions"])
		if err != nil {
			return in, err
		}
		for _, version := range versions {
			if !inputReferencesPresent(version["references"]) {
				continue
			}
			refs, err := canvasAssetObject(version["references"])
			if err != nil {
				return in, err
			}
			if err := detach(refs); err != nil {
				return in, err
			}
			setNode(version, "references", refs)
		}
		setNode(draft, "prompt_versions", versions)
		setNode(node, "generation_draft", draft)
		// Typed assignment marks these bindings present in the original Pydantic
		// flow; preserve that distinction for the omission fallback as well.
		if kind == "video" {
			provided, err := canvasAssetObject(in.supplied[id]["generation_draft"])
			if err != nil {
				return in, err
			}
			if provided == nil {
				provided = map[string]json.RawMessage{}
			}
			provided["design_references"] = draft["design_references"]
			setNode(in.supplied[id], "generation_draft", provided)
		}
	}
	return in, nil
}
