package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

// NormalizeInputVersions is a pure preparation step. The storage writer adds
// current dependencies, Assets preparation and final transaction rechecks.
// Current snapshots are read as stored; no paid request or output is recomputed.
func NormalizeInputVersions(raw json.RawMessage, current Canvas) (CanvasInput, error) {
	in, err := decodeCanvas(raw, true)
	if err != nil {
		return CanvasInput{}, err
	}
	var oldNodes, oldEdges []entityedit.Item
	if len(current.Nodes) > 0 {
		if err = json.Unmarshal(current.Nodes, &oldNodes); err != nil {
			return CanvasInput{}, canvasError("invalid_input_version", "原节点无效")
		}
	}
	if len(current.Edges) > 0 {
		if err = json.Unmarshal(current.Edges, &oldEdges); err != nil {
			return CanvasInput{}, canvasError("invalid_input_version", "原连线无效")
		}
	}
	old := map[string]entityedit.Item{}
	for _, node := range oldNodes {
		old[entityedit.ID(node)] = node
	}
	nodes, edges := entityedit.Clone(in.Nodes), entityedit.Clone(in.Edges)
	for _, node := range nodes {
		kind, id := nodeString(node, "kind"), entityedit.ID(node)
		if kind == "text" || len(node["generation_draft"]) == 0 || string(node["generation_draft"]) == "null" {
			continue
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil {
			return CanvasInput{}, err
		}
		stored, err := canvasAssetObject(old[id]["generation_draft"])
		if err != nil {
			return CanvasInput{}, err
		}
		supplied, err := canvasAssetObject(in.supplied[id]["generation_draft"])
		if err != nil {
			return CanvasInput{}, err
		}
		if _, explicit := supplied["prompt_versions"]; !explicit {
			versions, err := inputPromptVersions(stored["prompt_versions"])
			if err != nil {
				return CanvasInput{}, err
			}
			active := nodeString(stored, "active_prompt_version_id")
			if len(versions) > 0 && active != "" {
				for _, version := range versions {
					if entityedit.ID(version) == active {
						version["prompt"] = draft["prompt"]
					}
				}
				setNode(draft, "prompt_versions", versions)
				setNode(draft, "active_prompt_version_id", active)
				draft, err = normalizeDraftMap(kind, draft)
				if err != nil {
					return CanvasInput{}, err
				}
			}
		}
		previous, err := inputPromptVersions(stored["prompt_versions"])
		if err != nil {
			return CanvasInput{}, err
		}
		oldVersions := map[string]entityedit.Item{}
		for _, version := range previous {
			oldVersions[entityedit.ID(version)] = version
		}
		versions, err := inputPromptVersions(draft["prompt_versions"])
		if err != nil {
			return CanvasInput{}, err
		}
		oldActive, active := nodeString(stored, "active_prompt_version_id"), nodeString(draft, "active_prompt_version_id")
		for _, version := range versions {
			id := entityedit.ID(version)
			if !inputReferencesPresent(version["references"]) && inputReferencesPresent(oldVersions[id]["references"]) {
				refs, err := NormalizeInputReferences(oldVersions[id]["references"])
				if err != nil {
					return CanvasInput{}, err
				}
				version["references"] = refs
			}
			if !inputReferencesPresent(version["references"]) && id == oldActive && id != active {
				data, _ := json.Marshal(stored)
				refs, err := CaptureInputReferences(data, oldEdges, entityedit.ID(node))
				if err != nil {
					return CanvasInput{}, err
				}
				version["references"] = refs
			}
		}
		setNode(draft, "prompt_versions", versions)
		chosen := inputActiveVersion(versions, active)
		if chosen == nil {
			return CanvasInput{}, canvasError("invalid_input_version", "当前输入版本缺失")
		}
		if active != oldActive && inputReferencesPresent(chosen["references"]) {
			refs, err := canvasAssetObject(chosen["references"])
			if err != nil {
				return CanvasInput{}, err
			}
			var incoming []entityedit.Item
			if json.Unmarshal(refs["incoming_edges"], &incoming) != nil {
				return CanvasInput{}, canvasError("invalid_input_version", "保存的输入连线无效")
			}
			for _, edge := range incoming {
				if nodeString(edge, "target_node_id") != id {
					return CanvasInput{}, canvasError("invalid_input_version", "输入版本引用必须属于当前节点")
				}
			}
			fields, err := contracts.DraftReferenceFields(kind)
			if err != nil {
				return CanvasInput{}, err
			}
			for _, field := range fields {
				if field == "omitted_asset_ids" && len(refs[field]) == 0 { delete(draft,field); continue }
				if field == "mode" && string(refs[field]) == "null" {
					continue
				}
				draft[field] = refs[field]
			}
			if kind == "video" {
				workflow, err := canvasAssetObject(draft["workflow_parameters"])
				if err != nil {
					return CanvasInput{}, err
				}
				if workflow == nil {
					workflow = map[string]json.RawMessage{}
				}
				workflow["video_subject_to_replace"] = refs["legacy_subject"]
				setNode(draft, "workflow_parameters", workflow)
			}
			draft, err = normalizeDraftMap(kind, draft)
			if err != nil {
				return CanvasInput{}, err
			}
			// Restoring a typed saved snapshot explicitly supplies its fields.
			// Later legacy-client fallbacks must not reapply the departing input.
			setNode(in.supplied[id], "generation_draft", draft)
			kept := []entityedit.Item{}
			for _, edge := range edges {
				if nodeString(edge, "target_node_id") != id {
					kept = append(kept, edge)
				}
			}
			edges = append(kept, entityedit.Clone(incoming)...)
			versions, err = inputPromptVersions(draft["prompt_versions"])
			if err != nil {
				return CanvasInput{}, err
			}
			chosen = inputActiveVersion(versions, active)
			if chosen == nil {
				return CanvasInput{}, canvasError("invalid_input_version", "恢复的输入版本缺失")
			}
		}
		data, _ := json.Marshal(draft)
		references, err := CaptureInputReferences(data, edges, id)
		if err != nil {
			return CanvasInput{}, err
		}
		chosen["references"] = references
		setNode(draft, "prompt_versions", versions)
		setNode(node, "generation_draft", draft)
	}
	in.Nodes, in.Edges = nodes, edges
	candidate, err := json.Marshal(in)
	if err != nil {
		return CanvasInput{}, err
	}
	normalized, err := decodeCanvas(candidate, true)
	if err != nil {
		return CanvasInput{}, err
	}
	normalized.supplied = in.supplied
	normalized.rawRequest = slices.Clone(raw)
	return normalized, nil
}
func inputReferencesPresent(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }
func inputPromptVersions(raw json.RawMessage) ([]entityedit.Item, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var versions []entityedit.Item
	if json.Unmarshal(raw, &versions) != nil {
		return nil, canvasError("invalid_input_version", "原输入版本列表无效")
	}
	for _, version := range versions {
		if version == nil {
			return nil, canvasError("invalid_input_version", "原输入版本记录无效")
		}
	}
	return entityedit.Clone(versions), nil
}
func inputActiveVersion(versions []entityedit.Item, id string) entityedit.Item {
	for _, version := range versions {
		if entityedit.ID(version) == id {
			return version
		}
	}
	return nil
}
func normalizeDraftMap(kind string, draft map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	normalized, err := NormalizeMediaDraft(kind, raw)
	if err != nil {
		return nil, err
	}
	return canvasAssetObject(normalized)
}

// NormalizeForCurrent uses the original supplied-field mask, not a second
// serialization with defaults that would turn omissions into explicit clears.
func (in CanvasInput) NormalizeForCurrent(current Canvas) (CanvasInput, error) {
	raw := in.rawRequest
	if len(raw) == 0 {
		var err error
		raw, err = json.Marshal(in)
		if err != nil {
			return CanvasInput{}, err
		}
	}
	return NormalizeInputVersions(raw, current)
}
