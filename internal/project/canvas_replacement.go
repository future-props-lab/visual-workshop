package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

func designCategory(id, name string) bool {
	return slices.Contains([]string{"character", "scene", "prop", "props"}, id) || slices.Contains([]string{"角色", "人设", "角色卡", "场景", "场景卡", "道具", "道具卡"}, textutil.Trim(name))
}

// Replacement preserves server-owned output selection and clears approval when
// text changes. It does not reinterpret an existing media document as text.
func (in CanvasInput) Replacement(current Canvas) (Canvas, error) {
	old := []entityedit.Item{}
	if json.Unmarshal(current.Nodes, &old) != nil {
		return Canvas{}, canvasError("invalid_canvas", "原画布无效，禁止覆盖")
	}
	oldNodes := map[string]entityedit.Item{}
	for _, node := range old {
		if !in.mediaPrepared && nodeString(node, "kind") != "text" {
			return Canvas{}, mediaCanvasUnavailable()
		}
		oldNodes[entityedit.ID(node)] = node
	}
	categories := in.Categories
	var oldCategories []Category
	if json.Unmarshal(current.Categories, &oldCategories) != nil {
		return Canvas{}, canvasError("invalid_canvas", "原分类无效")
	}
	if categories == nil {
		categories = oldCategories
	}
	if len(categories) == 0 {
		_ = json.Unmarshal(DefaultCategories(), &categories)
	}
	oldNames := map[string]string{}
	for _, c := range oldCategories {
		oldNames[c.ID] = c.Name
	}
	known := map[string]Category{}
	for _, c := range categories {
		if designCategory(c.ID, c.Name) && oldNames[c.ID] != c.Name {
			return Canvas{}, canvasError("design_card_required", "设定分类由设定库提供")
		}
		known[c.ID] = c
	}
	nodes := entityedit.Clone(in.Nodes)
	for _, node := range nodes {
		previous := oldNodes[entityedit.ID(node)]
		kind := nodeString(node, "kind")
		if previous != nil && kind != nodeString(previous, "kind") {
			return Canvas{}, canvasError("invalid_canvas", "已有节点不能改变媒体类型")
		}
		if in.mediaPrepared {
			if err := preserveCanvasBindings(node, previous, in.supplied[entityedit.ID(node)]); err != nil {
				return Canvas{}, err
			}
		}
		category, group := nodeString(node, "category_id"), nodeString(node, "group")
		if category != "" {
			if _, ok := known[category]; !ok {
				return Canvas{}, canvasError("invalid_canvas", "节点分类不存在")
			}
		}
		if group != "" && (category == "" || !slices.Contains(known[category].Groups, group)) {
			return Canvas{}, canvasError("invalid_canvas", "节点分组不存在")
		}
		if designCategory(category, known[category].Name) && (nodeString(previous, "category_id") != category || nodeString(previous, "group") != group || nodeString(previous, "asset_id") != nodeString(node, "asset_id")) {
			return Canvas{}, canvasError("design_card_required", "请从设定库引入角色、场景或道具")
		}
		if _, ok := in.supplied[entityedit.ID(node)]["approved"]; !ok {
			if prior, exists := previous["approved"]; exists {
				node["approved"] = slices.Clone(prior)
			}
		}
		if kind == "text" && nodeString(node, "text") != nodeString(previous, "text") {
			setNode(node, "approved", false)
		}
		for _, key := range []string{"output_sequence", "final_output_id", "final_version"} {
			if prior, ok := previous[key]; ok {
				node[key] = slices.Clone(prior)
			} else {
				var initial any
				if key == "output_sequence" {
					initial = 0
				}
				setNode(node, key, initial)
			}
		}
	}
	groups := in.Groups
	if groups == nil {
		var prior []CanvasGroup
		if err := json.Unmarshal(current.Groups, &prior); err != nil {
			return Canvas{}, err
		}
		groups = []CanvasGroup{}
		present := map[string]bool{}
		for _, n := range nodes {
			present[entityedit.ID(n)] = true
		}
		for _, g := range prior {
			members := []string{}
			for _, id := range g.Nodes {
				if present[id] {
					members = append(members, id)
				}
			}
			if len(members) >= 2 {
				g.Nodes = members
				groups = append(groups, g)
			}
		}
	}
	cards := in.Cards
	if cards == nil {
		cards = slices.Clone(current.Cards)
	}
	if cards == nil {
		cards = []string{}
	}
	result := current
	result.Nodes, _ = json.Marshal(nodes)
	result.Edges, _ = json.Marshal(in.Edges)
	result.Categories, _ = json.Marshal(categories)
	result.Groups, _ = json.Marshal(groups)
	result.Cards = cards
	return result, nil
}
