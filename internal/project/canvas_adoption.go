package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

func validateCanvasAdoption(current, candidate Canvas, nodes []entityedit.Item, old map[string]entityedit.Item, facts CanvasDependencies) error {
	previousNodes, err := canvasNodes(current.Nodes)
	if err != nil {
		return err
	}
	previous, err := canvasDesignReferences(previousNodes)
	if err != nil {
		return err
	}
	incoming, err := canvasDesignReferences(nodes)
	if err != nil {
		return err
	}
	// Only newly introduced tuples require consulting output history. Unrelated
	// historical rows are not reinterpreted during an unchanged draft save.
	needsHistory := false
	for ref := range incoming {
		if !previous[ref] {
			needsHistory = true
			break
		}
	}
	// Output revisions are immutable history, including deleted/archived cards.
	for _, output := range facts.Outputs {
		if !needsHistory {
			break
		}
		if output.ProjectID != candidate.ProjectID {
			continue
		}
		revision, err := canvasAssetObject(output.InputRevision)
		if err != nil {
			return err
		}
		refs, err := canvasAssetObject(revision["references"])
		if err != nil {
			return err
		}
		entries, err := decodeDesignReferences(refs["design_references"])
		if err != nil {
			return err
		}
		for _, entry := range entries {
			previous[entry] = true
		}
	}
	needed := map[string]bool{}
	attached := map[string]bool{}
	for _, id := range candidate.Cards {
		if !slices.Contains(current.Cards, id) {
			needed[id] = true
		}
	}
	for _, node := range nodes {
		card := nodeString(node, "design_card_id")
		if nodeString(node, "kind") == "image" && card != "" && card != nodeString(old[entityedit.ID(node)], "design_card_id") {
			needed[card] = true
			attached[card] = true
		}
	}
	fresh := []canvasDesignReference{}
	for ref := range incoming {
		if !previous[ref] {
			fresh = append(fresh, ref)
			needed[ref.Card] = true
			attached[ref.Card] = true
		}
	}
	for card := range attached {
		if !slices.Contains(candidate.Cards, card) {
			return canvasError("project_card_required", "请先将设定卡收录到当前项目")
		}
	}
	data := map[string]map[string]json.RawMessage{}
	for id := range needed {
		card, exists := facts.Cards[id]
		if !exists {
			return canvasError("invalid_design_card", "设定卡不可用或已归档")
		}
		value, err := canvasAssetObject(card.Data)
		if err != nil || value == nil {
			return canvasError("invalid_design_card", "原设定卡数据无效")
		}
		var archived bool
		if len(value["archived"]) > 0 && string(value["archived"]) != "null" && json.Unmarshal(value["archived"], &archived) != nil {
			return canvasError("invalid_design_card", "原设定卡归档状态无效")
		}
		if archived {
			return canvasError("invalid_design_card", "设定卡不可用或已归档")
		}
		data[id] = value
	}
	for _, ref := range fresh {
		if facts.Cards[ref.Card].Revision != ref.Revision || nodeString(data[ref.Card], "adopted_asset_id") == "" {
			return canvasError("design_card_changed", "设定卡已更新，请重新选择采用图")
		}
	}
	var categories []Category
	if json.Unmarshal(candidate.Categories, &categories) != nil {
		return canvasError("invalid_canvas", "分类无效")
	}
	categoryNames := map[string]string{}
	for _, category := range categories {
		categoryNames[category.ID] = category.Name
	}
	for _, node := range nodes {
		card := nodeString(node, "design_card_id")
		category := nodeString(node, "category_id")
		if nodeString(node, "kind") == "image" && data[card] != nil {
			required := DesignCategoryKind(category, categoryNames[category])
			if required != "" && nodeString(data[card], "kind") != required {
				return canvasError("invalid_design_card", "请选择对应类型的设定卡")
			}
		}
	}
	return nil
}

// CanvasCardIDs is a bounded candidate projection for the storage adapter. It
// does not request an account-wide scan or imply that a card is usable.
func CanvasCardIDs(canvas Canvas) ([]string, error) {
	nodes, err := canvasNodes(canvas.Nodes)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, id := range canvas.Cards {
		ids[id] = true
	}
	for _, node := range nodes {
		if nodeString(node, "kind") == "image" {
			if id := nodeString(node, "design_card_id"); id != "" {
				ids[id] = true
			}
		}
	}
	references, err := canvasDesignReferences(nodes)
	if err != nil {
		return nil, err
	}
	for ref := range references {
		ids[ref.Card] = true
	}
	return sortedCanvasAssets(ids), nil
}
