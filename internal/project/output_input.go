package project

import (
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/google/uuid"
)

// FreezeGenerationInput records the editor input submitted by this request,
// before resolved upstream text is appended to the supplier prompt. It does not
// replace the normalized paid payload or read a later canvas at completion.
func FreezeGenerationInput(node entityedit.Item, edges, resolved []entityedit.Item, arguments json.RawMessage) (json.RawMessage, error) {
	if node == nil || !slicesMediaKind(nodeString(node, "kind")) || entityedit.ID(node) == "" {
		return nil, canvasError("invalid_input_version", "生成输入节点无效")
	}
	cloned := entityedit.Clone([]entityedit.Item{node})[0]
	draft, err := canvasAssetObject(cloned["generation_draft"])
	if err != nil {
		return nil, err
	}
	if draft == nil {
		draft = map[string]json.RawMessage{}
	}
	requested, err := canvasAssetObject(arguments)
	if err != nil || requested == nil {
		return nil, canvasError("invalid_input_version", "提交的生成输入无效")
	}
	if nodeString(requested, "kind") != nodeString(node, "kind") {
		return nil, canvasError("canvas_kind_mismatch", "生成输入与节点类型不匹配")
	}
	originalPrompt, suppliedPrompt := draft["prompt"], nodeString(requested, "prompt")
	var originalText string
	hasOriginal := len(originalPrompt) > 0 && string(originalPrompt) != "null" && json.Unmarshal(originalPrompt, &originalText) == nil
	for key, value := range requested {
		if key != "kind" && key != "canvas_node_id" && key != "expected_canvas_revision" {
			draft[key] = append(json.RawMessage{}, value...)
		}
	}
	if hasOriginal && textutil.Trim(originalText) == textutil.Trim(suppliedPrompt) {
		draft["prompt"] = originalPrompt
	}
	setNode(cloned, "generation_draft", draft)
	return FreezeCanvasOutputInput(cloned, edges, resolved)
}

// FreezeCanvasOutputInput preserves the actual input at upload registration.
// Resolved upstream facts must come from the provider's current SQL transaction,
// never a newer canvas or an untrusted provider/model response.
func FreezeCanvasOutputInput(node entityedit.Item, edges, resolved []entityedit.Item) (json.RawMessage, error) {
	kind, id := nodeString(node, "kind"), entityedit.ID(node)
	if !slicesMediaKind(kind) || id == "" {
		return nil, canvasError("invalid_input_version", "输出输入节点无效")
	}
	draft, err := canvasAssetObject(node["generation_draft"])
	if err != nil {
		return nil, err
	}
	if draft == nil {
		draft = map[string]json.RawMessage{}
	}
	activeID := draft["active_prompt_version_id"]
	if !inputReferencesPresent(activeID) {
		activeID = json.RawMessage(`null`)
	}
	versions, err := inputPromptVersions(draft["prompt_versions"])
	if err != nil {
		return nil, err
	}
	var active string
	_ = json.Unmarshal(activeID, &active)
	name := json.RawMessage(`null`)
	if version := inputActiveVersion(versions, active); version != nil && inputReferencesPresent(version["name"]) {
		name = version["name"]
	}
	delete(draft, "prompt_versions")
	delete(draft, "active_prompt_version_id")
	raw, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	references, err := CaptureInputReferences(raw, edges, id)
	if err != nil {
		return nil, err
	}
	refs, err := canvasAssetObject(references)
	if err != nil {
		return nil, err
	}
	incoming, err := dependencyEdges(refs["incoming_edges"])
	if err != nil {
		return nil, err
	}
	byEdge := map[string]entityedit.Item{}
	for _, item := range resolved {
		if edge := nodeString(item, "edge_id"); edge != "" {
			byEdge[edge] = item
		}
	}
	complete := true
	for _, edge := range incoming {
		item := byEdge[entityedit.ID(edge)]
		if output := nodeString(item, "output_id"); output != "" {
			setNode(edge, "binding", "fixed")
			setNode(edge, "output_id", output)
		} else {
			complete = false
		}
	}
	setNode(refs, "incoming_edges", incoming)
	normalized, err := contracts.OutputDraft(kind, raw)
	if err != nil {
		return nil, err
	}
	canonical, err := NormalizeMediaDraft(kind, normalized)
	if err != nil {
		return nil, err
	}
	draft, err = canvasAssetObject(canonical)
	if err != nil {
		return nil, err
	}
	delete(draft, "prompt_versions")
	delete(draft, "active_prompt_version_id")
	normalized, err = json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"id": uuid.NewString(), "kind": kind, "status": "complete", "prompt_version_id": activeID, "prompt_version_name": name, "draft": json.RawMessage(normalized), "references": refs, "submitted_prompt": "", "resolved_inputs": entityedit.Clone(resolved)}
	if resolved == nil {
		result["resolved_inputs"] = []entityedit.Item{}
	}
	if !complete {
		result["status"] = "partial"
	}
	return json.Marshal(result)
}
func slicesMediaKind(kind string) bool { return kind == "image" || kind == "video" || kind == "audio" }
