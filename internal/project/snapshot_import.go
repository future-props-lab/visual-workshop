package project

import (
	"encoding/json"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// SnapshotCanvas remaps a portable project canvas into a new project. Node,
// edge and group identities are replaced; account-scoped design references and
// model identities are removed because they do not travel with the archive.
type SnapshotCanvas struct {
	Nodes        json.RawMessage
	Edges        json.RawMessage
	Groups       json.RawMessage
	ModelDropped []string
}

func snapshotCanvasError(message string) error {
	return fault.New(422, "invalid_project_snapshot", message)
}

// SnapshotEdgeIDs lists every edge identity declared by the canvas, its saved
// input versions and the imported output histories.
func SnapshotEdgeIDs(nodesRaw, edgesRaw json.RawMessage, outputs []json.RawMessage) ([]string, error) {
	seen := map[string]bool{}
	order := []string{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	var edges []entityedit.Item
	if len(edgesRaw) > 0 && json.Unmarshal(edgesRaw, &edges) != nil {
		return nil, snapshotCanvasError("项目画布连线无效")
	}
	for _, edge := range edges {
		add(entityedit.ID(edge))
	}
	var nodes []entityedit.Item
	if json.Unmarshal(nodesRaw, &nodes) != nil {
		return nil, snapshotCanvasError("项目画布结构无效")
	}
	for _, node := range nodes {
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil || draft == nil {
			continue
		}
		lists := []map[string]json.RawMessage{draft}
		var versions []map[string]json.RawMessage
		if json.Unmarshal(draft["prompt_versions"], &versions) == nil {
			for _, version := range versions {
				var refs map[string]json.RawMessage
				if json.Unmarshal(version["references"], &refs) == nil && refs != nil {
					lists = append(lists, refs)
				}
			}
		}
		for _, refs := range lists {
			var incoming []entityedit.Item
			if json.Unmarshal(refs["incoming_edges"], &incoming) == nil {
				for _, edge := range incoming {
					add(entityedit.ID(edge))
				}
			}
		}
	}
	for _, raw := range outputs {
		var out struct {
			InputSnapshot []entityedit.Item `json:"input_snapshot"`
			InputRevision *struct {
				References struct {
					IncomingEdges []entityedit.Item `json:"incoming_edges"`
				} `json:"references"`
				ResolvedInputs []entityedit.Item `json:"resolved_inputs"`
			} `json:"input_revision"`
		}
		if json.Unmarshal(raw, &out) != nil {
			return nil, snapshotCanvasError("节点输出历史无效")
		}
		for _, item := range out.InputSnapshot {
			add(rawString(item, "edge_id"))
		}
		if out.InputRevision != nil {
			for _, edge := range out.InputRevision.References.IncomingEdges {
				add(entityedit.ID(edge))
			}
			for _, item := range out.InputRevision.ResolvedInputs {
				add(rawString(item, "edge_id"))
			}
		}
	}
	return order, nil
}

func remapSnapshotRefs(refs map[string]json.RawMessage, edges, assets map[string]string) error {
	if raw, ok := refs["design_references"]; ok && len(raw) > 0 && string(raw) != "null" {
		refs["design_references"] = json.RawMessage(`[]`)
	}
	if raw, ok := refs["reference_subjects"]; ok && len(raw) > 0 && string(raw) != "null" {
		var value map[string]json.RawMessage
		if json.Unmarshal(raw, &value) == nil {
			next := map[string]json.RawMessage{}
			for key, item := range value {
				if id, ok := strings.CutPrefix(key, "asset:"); ok {
					if mapped, found := assets[id]; found {
						next["asset:"+mapped] = item
					}
					continue
				}
				if id, ok := strings.CutPrefix(key, "edge:"); ok {
					if mapped, found := edges[id]; found {
						next["edge:"+mapped] = item
					}
					continue
				}
				next[key] = item
			}
			refs["reference_subjects"], _ = json.Marshal(next)
		}
	}
	if raw, ok := refs["reference_order"]; ok && len(raw) > 0 && string(raw) != "null" {
		var order []string
		if json.Unmarshal(raw, &order) == nil {
			next := make([]string, 0, len(order))
			for _, key := range order {
				if id, ok := strings.CutPrefix(key, "asset:"); ok {
					if mapped, found := assets[id]; found {
						next = append(next, "asset:"+mapped)
					}
					continue
				}
				if id, ok := strings.CutPrefix(key, "edge:"); ok {
					if mapped, found := edges[id]; found {
						next = append(next, "edge:"+mapped)
					}
					continue
				}
				next = append(next, key)
			}
			refs["reference_order"], _ = json.Marshal(next)
		}
	}
	if raw, ok := refs["prompt_reference_names"]; ok && len(raw) > 0 && string(raw) != "null" {
		var names map[string]json.RawMessage
		if json.Unmarshal(raw, &names) == nil {
			next := map[string]json.RawMessage{}
			for id, name := range names {
				if mapped, found := assets[id]; found {
					next[mapped] = name
				}
			}
			refs["prompt_reference_names"], _ = json.Marshal(next)
		}
	}
	return nil
}

func remapSnapshotIncoming(refs map[string]json.RawMessage, nodes, edges, outputs map[string]string) error {
	raw, ok := refs["incoming_edges"]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var incoming []entityedit.Item
	if json.Unmarshal(raw, &incoming) != nil {
		return snapshotCanvasError("项目画布输入连线无效")
	}
	for _, edge := range incoming {
		id := edges[entityedit.ID(edge)]
		source, target := nodes[rawString(edge, "source_node_id")], nodes[rawString(edge, "target_node_id")]
		if id == "" || source == "" || target == "" {
			return snapshotCanvasError("项目画布输入连线引用的节点不存在")
		}
		setRaw(edge, "id", id)
		setRaw(edge, "source_node_id", source)
		setRaw(edge, "target_node_id", target)
		if binding := rawString(edge, "binding"); binding == "fixed" {
			next, found := outputs[rawString(edge, "output_id")]
			if !found {
				return snapshotCanvasError("输入版本的固定引用输出不存在")
			}
			setRaw(edge, "output_id", next)
		}
	}
	refs["incoming_edges"], _ = json.Marshal(incoming)
	return nil
}

// ImportSnapshotCanvas rewrites asset, node, edge and group identities. Node
// models become unbound because model catalog identities are account-scoped.
func ImportSnapshotCanvas(nodesRaw, edgesRaw, groupsRaw json.RawMessage, assets, nodes, edges, outputs map[string]string) (SnapshotCanvas, error) {
	var out SnapshotCanvas
	var nodeItems, edgeItems []entityedit.Item
	if json.Unmarshal(nodesRaw, &nodeItems) != nil {
		return out, snapshotCanvasError("项目画布结构无效")
	}
	if len(edgesRaw) > 0 && json.Unmarshal(edgesRaw, &edgeItems) != nil {
		return out, snapshotCanvasError("项目画布连线无效")
	}
	for _, node := range nodeItems {
		old := entityedit.ID(node)
		next, ok := nodes[old]
		if !ok {
			return out, snapshotCanvasError("项目画布节点编号缺失")
		}
		if asset := rawString(node, "asset_id"); asset != "" {
			mapped, ok := assets[asset]
			if !ok {
				return out, snapshotCanvasError("项目画布引用的素材未包含在快照中")
			}
			setRaw(node, "asset_id", mapped)
		}
		setRaw(node, "generation_task_id", nil)
		if rawString(node, "kind") == "image" {
			setRaw(node, "generation_batch_id", nil)
			setRaw(node, "design_card_id", nil)
			setRaw(node, "design_card_revision", nil)
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil {
			return out, err
		}
		if draft != nil {
			if err := remapSnapshotRefs(draft, edges, assets); err != nil {
				return out, err
			}
			if err := remapSnapshotIncoming(draft, nodes, edges, outputs); err != nil {
				return out, err
			}
			var versions []map[string]json.RawMessage
			if json.Unmarshal(draft["prompt_versions"], &versions) == nil {
				for _, version := range versions {
					var refs map[string]json.RawMessage
					if json.Unmarshal(version["references"], &refs) == nil && refs != nil {
						if err := remapSnapshotRefs(refs, edges, assets); err != nil {
							return out, err
						}
						if err := remapSnapshotIncoming(refs, nodes, edges, outputs); err != nil {
							return out, err
						}
						version["references"], _ = json.Marshal(refs)
					}
				}
				draft["prompt_versions"], _ = json.Marshal(versions)
			}
			if model := rawString(entityedit.Item(draft), "model_id"); model != "" {
				draft["model_id"] = json.RawMessage(`null`)
				out.ModelDropped = append(out.ModelDropped, old)
			}
			node["generation_draft"], _ = json.Marshal(draft)
		}
		setRaw(node, "id", next)
	}
	for _, edge := range edgeItems {
		old := entityedit.ID(edge)
		next, ok := edges[old]
		if !ok || next == "" {
			return out, snapshotCanvasError("项目画布连线编号缺失")
		}
		source, ok := nodes[rawString(edge, "source_node_id")]
		if !ok {
			return out, snapshotCanvasError("项目画布连线引用的节点不存在")
		}
		target, ok := nodes[rawString(edge, "target_node_id")]
		if !ok {
			return out, snapshotCanvasError("项目画布连线引用的节点不存在")
		}
		setRaw(edge, "id", next)
		setRaw(edge, "source_node_id", source)
		setRaw(edge, "target_node_id", target)
		if rawString(edge, "binding") == "fixed" {
			output, found := outputs[rawString(edge, "output_id")]
			if !found {
				return out, snapshotCanvasError("固定引用版本不属于上游节点")
			}
			setRaw(edge, "output_id", output)
		}
	}
	var groupItems []entityedit.Item
	if len(groupsRaw) > 0 && string(groupsRaw) != "null" {
		if json.Unmarshal(groupsRaw, &groupItems) != nil {
			return out, snapshotCanvasError("项目画布分组无效")
		}
		for _, group := range groupItems {
			var members []string
			if json.Unmarshal(group["node_ids"], &members) == nil {
				next := make([]string, 0, len(members))
				for _, id := range members {
					if mapped, ok := nodes[id]; ok {
						next = append(next, mapped)
					}
				}
				setRaw(group, "node_ids", next)
			}
		}
	}
	var err error
	if out.Nodes, err = json.Marshal(nodeItems); err != nil {
		return out, err
	}
	if out.Edges, err = json.Marshal(edgeItems); err != nil {
		return out, err
	}
	if out.Groups, err = json.Marshal(groupItems); err != nil {
		return out, err
	}
	return out, nil
}

// SnapshotScript follows imported settings and detaches account design cards.
func SnapshotScript(episodes json.RawMessage, settings map[string]string) (json.RawMessage, bool) {
	remapped := RemapScriptSettings(episodes, settings)
	var list []map[string]any
	if json.Unmarshal(remapped, &list) != nil {
		return remapped, false
	}
	detached := false
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			for _, key := range []string{"scene_card_id", "character_card_ids", "prop_card_ids", "character_bindings", "prop_bindings"} {
				if value, ok := scene[key]; ok && value != nil {
					detached = true
					if key == "scene_card_id" {
						scene[key] = nil
					} else {
						scene[key] = []any{}
					}
				}
			}
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				blocks, _ := shot["blocks"].([]any)
				for _, rawBlock := range blocks {
					block, _ := rawBlock.(map[string]any)
					if value, ok := block["speaker_card_id"]; ok && value != nil {
						detached = true
						block["speaker_card_id"] = nil
					}
				}
			}
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		return remapped, detached
	}
	return out, detached
}

// SnapshotStoryboard follows imported nodes and previs scenes and detaches
// account design cards.
func SnapshotStoryboard(shots json.RawMessage, nodes, scenes map[string]string) (json.RawMessage, bool) {
	var list []map[string]any
	if json.Unmarshal(shots, &list) != nil {
		return shots, false
	}
	detached := false
	for _, shot := range list {
		for _, key := range []string{"image_node_id", "video_node_id", "origin_node_id"} {
			if value, ok := shot[key].(string); ok && value != "" {
				if next, found := nodes[value]; found {
					shot[key] = next
				} else {
					shot[key] = nil
				}
			}
		}
		if cards, ok := shot["card_ids"].([]any); ok && len(cards) > 0 {
			detached = true
			shot["card_ids"] = []any{}
		}
		previs, _ := shot["previs"].(map[string]any)
		if previs != nil {
			if id, _ := previs["scene_id"].(string); id != "" {
				if next, found := scenes[id]; found {
					previs["scene_id"] = next
					previs["stage_revision"] = 0
				} else {
					shot["previs"] = nil
					detached = true
				}
			}
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		return shots, detached
	}
	return out, detached
}

// SnapshotAcceptanceDocument follows imported node and asset identities.
func SnapshotAcceptanceDocument(document json.RawMessage, nodes, assets map[string]string) json.RawMessage {
	var value map[string]any
	if json.Unmarshal(document, &value) != nil {
		return document
	}
	if ids, ok := value["node_ids"].([]any); ok {
		next := make([]any, 0, len(ids))
		for _, raw := range ids {
			if id, _ := raw.(string); id != "" {
				if mapped, found := nodes[id]; found {
					next = append(next, mapped)
				}
			}
		}
		value["node_ids"] = next
	}
	criteria, _ := value["criteria"].([]any)
	for _, raw := range criteria {
		criterion, _ := raw.(map[string]any)
		remapStringList(criterion["reference_asset_ids"], assets)
	}
	out, err := json.Marshal(value)
	if err != nil {
		return document
	}
	return out
}
