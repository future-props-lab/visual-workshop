package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// CanvasDependencies contains only Visual-owned facts needed to validate a
// candidate document. Storage reads these under its own account/transaction.
// This does not confer access to asset bytes or replace Assets preparation.
type CanvasTask struct{ ProjectID, Kind string }
type CanvasOutput struct {
	ID, ProjectID, NodeID        string
	InputRevision, InputSnapshot json.RawMessage
}
type CanvasCard struct {
	Revision int64
	Data     json.RawMessage
}
type CanvasDependencies struct {
	Tasks   map[string]CanvasTask
	Outputs []CanvasOutput
	Cards   map[string]CanvasCard
}
type canvasDesignReference struct {
	Card     string `json:"card_id"`
	Revision int64  `json:"card_revision"`
	Asset    string `json:"asset_id"`
}

func DesignCategoryKind(id, name string) string {
	if id == "character" || slices.Contains([]string{"角色", "人设", "角色卡"}, name) {
		return "character"
	}
	if id == "scene" || slices.Contains([]string{"场景", "场景卡"}, name) {
		return "scene"
	}
	if id == "prop" || id == "props" || slices.Contains([]string{"道具", "道具卡"}, name) {
		return "prop"
	}
	return ""
}
func canvasNodes(raw json.RawMessage) ([]entityedit.Item, error) {
	var nodes []entityedit.Item
	if json.Unmarshal(raw, &nodes) != nil {
		return nil, canvasError("invalid_canvas", "原画布节点无效")
	}
	return nodes, nil
}
func canvasNodeMap(raw json.RawMessage) (map[string]entityedit.Item, error) {
	nodes, err := canvasNodes(raw)
	if err != nil {
		return nil, err
	}
	result := map[string]entityedit.Item{}
	for _, node := range nodes {
		if node == nil || entityedit.ID(node) == "" || result[entityedit.ID(node)] != nil {
			return nil, canvasError("invalid_canvas", "原画布节点标识无效")
		}
		result[entityedit.ID(node)] = node
	}
	return result, nil
}
func canvasDesignReferences(nodes []entityedit.Item) (map[canvasDesignReference]bool, error) {
	result := map[canvasDesignReference]bool{}
	for _, node := range nodes {
		if nodeString(node, "kind") != "video" {
			continue
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil {
			return nil, err
		}
		versions := []map[string]json.RawMessage{draft}
		prompts, err := inputPromptVersions(draft["prompt_versions"])
		if err != nil {
			return nil, err
		}
		for _, prompt := range prompts {
			refs, err := canvasAssetObject(prompt["references"])
			if err != nil {
				return nil, err
			}
			versions = append(versions, refs)
		}
		for _, version := range versions {
			refs, err := decodeDesignReferences(version["design_references"])
			if err != nil {
				return nil, err
			}
			for _, ref := range refs {
				result[ref] = true
			}
		}
	}
	return result, nil
}
func decodeDesignReferences(raw json.RawMessage) ([]canvasDesignReference, error) {
	if !inputReferencesPresent(raw) {
		return nil, nil
	}
	var refs []canvasDesignReference
	if json.Unmarshal(raw, &refs) != nil {
		return nil, canvasError("invalid_canvas", "原设定引用无效")
	}
	for _, ref := range refs {
		if ref.Card == "" || ref.Asset == "" || ref.Revision < 0 {
			return nil, canvasError("invalid_canvas", "原设定引用无效")
		}
	}
	return refs, nil
}
func savedInputEdges(nodes []entityedit.Item) ([]entityedit.Item, error) {
	result := []entityedit.Item{}
	for _, node := range nodes {
		if nodeString(node, "kind") == "text" {
			continue
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil {
			return nil, err
		}
		prompts, err := inputPromptVersions(draft["prompt_versions"])
		if err != nil {
			return nil, err
		}
		for _, prompt := range prompts {
			refs, err := canvasAssetObject(prompt["references"])
			if err != nil {
				return nil, err
			}
			edges, err := dependencyEdges(refs["incoming_edges"])
			if err != nil {
				return nil, err
			}
			result = append(result, edges...)
		}
	}
	return result, nil
}
func dependencyEdges(raw json.RawMessage) ([]entityedit.Item, error) {
	if !inputReferencesPresent(raw) {
		return nil, nil
	}
	var edges []entityedit.Item
	if json.Unmarshal(raw, &edges) != nil {
		return nil, canvasError("invalid_canvas", "原历史连线无效")
	}
	for _, edge := range edges {
		if edge == nil {
			return nil, canvasError("invalid_canvas", "原历史连线无效")
		}
	}
	return edges, nil
}

// ValidateCanvasDependencies mirrors the existing CanvasDocuments checks for
// immutable output references, live card adoption and removal dependencies.
// Callers must re-read these facts under the final write transaction too.
func ValidateCanvasDependencies(current, candidate Canvas, facts CanvasDependencies) error {
	old, err := canvasNodeMap(current.Nodes)
	if err != nil {
		return err
	}
	nodes, err := canvasNodes(candidate.Nodes)
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, node := range nodes {
		present[entityedit.ID(node)] = true
	}
	removed := map[string]bool{}
	for id := range old {
		if !present[id] {
			removed[id] = true
		}
	}
	for _, node := range nodes {
		if nodeString(node, "kind") == "text" {
			continue
		}
		id := nodeString(node, "generation_task_id")
		if id == "" {
			continue
		}
		task, exists := facts.Tasks[id]
		if !exists {
			return canvasError("task_not_found", "节点生成任务不存在")
		}
		if task.ProjectID != candidate.ProjectID || task.Kind != nodeString(node, "kind") {
			return canvasError("scope_mismatch", "节点生成任务不属于当前项目")
		}
	}
	saved, err := savedInputEdges(nodes)
	if err != nil {
		return err
	}
	var edges []entityedit.Item
	if json.Unmarshal(candidate.Edges, &edges) != nil {
		return canvasError("invalid_canvas", "画布连线无效")
	}
	var oldEdges []entityedit.Item
	if json.Unmarshal(current.Edges, &oldEdges) != nil {
		return canvasError("invalid_canvas", "原画布连线无效")
	}
	inUse := func(message string) error { return fault.New(409, "node_in_use", message) }
	for _, edge := range saved {
		if removed[nodeString(edge, "source_node_id")] {
			return inUse("请先解除各输入版本的引用，再删除节点")
		}
	}
	for _, edge := range oldEdges {
		if removed[nodeString(edge, "source_node_id")] && !removed[nodeString(edge, "target_node_id")] {
			return inUse("请先解除下游输入引用，再删除节点")
		}
	}
	outputs := map[string]CanvasOutput{}
	for _, output := range facts.Outputs {
		if output.ProjectID != candidate.ProjectID {
			continue
		}
		outputs[output.ID] = output
		if len(removed) == 0 || removed[output.NodeID] {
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
		historical, err := dependencyEdges(refs["incoming_edges"])
		if err != nil {
			return err
		}
		snapshot, err := dependencyEdges(output.InputSnapshot)
		if err != nil {
			return err
		}
		for _, edge := range append(historical, snapshot...) {
			source := nodeString(edge, "source_node_id")
			if _, exists := edge["source_node_id"]; !exists {
				source = nodeString(edge, "node_id")
			}
			if removed[source] {
				return inUse("节点被历史输出的输入引用，不能删除")
			}
		}
	}
	for _, edge := range append(edges, saved...) {
		if nodeString(edge, "binding") == "fixed" {
			output, exists := outputs[nodeString(edge, "output_id")]
			if !exists || output.NodeID != nodeString(edge, "source_node_id") {
				return canvasError("invalid_output_reference", "输入版本不属于上游节点")
			}
		}
	}
	return validateCanvasAdoption(current, candidate, nodes, old, facts)
}
