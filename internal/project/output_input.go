package project

import (
	"encoding/json"

	"github.com/future-props-lab/fpl-kit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/google/uuid"
)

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
