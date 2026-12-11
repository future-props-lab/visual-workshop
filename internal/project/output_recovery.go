package project

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"strings"
)

// RecoverOutputInput projects only the historical submitted request. Current
// drafts supply a label only when exactly one saved prompt matches; they never
// supply missing references or turn an incomplete request into a complete one.
func RecoverOutputInput(taskID, nodeID, kind string, payload, stored json.RawMessage, node entityedit.Item) json.RawMessage {
	if inputReferencesPresent(stored) {
		return append(json.RawMessage{}, stored...)
	}
	var draft entityedit.Item
	if json.Unmarshal(payload, &draft) != nil || draft == nil {
		return nil
	}
	var prompt string
	if !inputReferencesPresent(draft["prompt"]) || json.Unmarshal(draft["prompt"], &prompt) != nil || !slicesMediaKind(kind) {
		return nil
	}
	complete := strings.TrimSpace(prompt) != ""
	fields := []string{"reference_asset_ids"}
	if kind == "video" {
		fields = append(fields, "video_asset_ids", "audio_asset_ids", "first_frame_asset_id", "last_frame_asset_id")
	}
	for _, f := range fields {
		if _, ok := draft[f]; !ok {
			complete = false
		}
	}
	delete(draft, "prompt_versions")
	delete(draft, "active_prompt_version_id")
	if complete {
		for _, f := range []string{"reference_subjects", "reference_order", "prompt_reference_names", "design_references"} {
			delete(draft, f)
		}
		if kind == "video" {
			var ids []string
			if json.Unmarshal(draft["reference_asset_ids"], &ids) != nil && inputReferencesPresent(draft["reference_asset_ids"]) {
				return nil
			}
			order := []string{}
			for _, id := range ids {
				order = append(order, "asset:"+id)
			}
			setNode(draft, "reference_order", order)
		}
	}
	var resolved []entityedit.Item
	if raw := draft["input_snapshot"]; inputReferencesPresent(raw) {
		if json.Unmarshal(raw, &resolved) != nil {
			return nil
		}
	}
	if nodeID == "" {
		nodeID = taskID
	}
	value := entityedit.Item{}
	setNode(value, "id", nodeID)
	setNode(value, "kind", kind)
	setNode(value, "generation_draft", draft)
	frozen, e := FreezeCanvasOutputInput(value, []entityedit.Item{}, resolved)
	if e != nil {
		return nil
	}
	var result entityedit.Item
	if json.Unmarshal(frozen, &result) != nil {
		return nil
	}
	setNode(result, "id", "legacy:"+taskID)
	setNode(result, "submitted_prompt", prompt)
	setNode(result, "status", "partial")
	if complete {
		setNode(result, "status", "recovered")
		var current entityedit.Item
		json.Unmarshal(node["generation_draft"], &current)
		versions, _ := inputPromptVersions(current["prompt_versions"])
		matched := []entityedit.Item{}
		for _, v := range versions {
			if strings.TrimSpace(nodeString(v, "prompt")) == strings.TrimSpace(prompt) {
				matched = append(matched, v)
			}
		}
		if len(matched) == 1 {
			setNode(result, "prompt_version_id", nodeString(matched[0], "id"))
			setNode(result, "prompt_version_name", nodeString(matched[0], "name"))
		}
	}
	out, e := json.Marshal(result)
	if e != nil {
		return nil
	}
	return out
}
