package storage

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/google/uuid"
)

type snapshotValidated struct {
	Nodes      json.RawMessage
	Edges      json.RawMessage
	Groups     json.RawMessage
	Categories json.RawMessage
	NodeKinds  map[string]string
	Scenes     []PrevisSceneInput
	Settings   []json.RawMessage
	Outputs    []json.RawMessage
	Accepted   json.RawMessage
}

type snapshotOutput struct {
	ID               string            `json:"id"`
	NodeID           string            `json:"node_id"`
	Version          int64             `json:"version"`
	Kind             string            `json:"kind"`
	AssetID          *string           `json:"asset_id"`
	InspectionAsset  *string           `json:"inspection_asset_id"`
	Text             *string           `json:"text"`
	Source           string            `json:"source"`
	GenerationTaskID *string           `json:"generation_task_id"`
	InputSnapshot    []entityedit.Item `json:"input_snapshot"`
	InputRevision    json.RawMessage   `json:"input_revision"`
	IsFinal          bool              `json:"is_final"`
	CreatedAt        string            `json:"created_at"`
}

func snapshotAcceptedError(message string) error {
	return fault.New(422, "invalid_project_snapshot", message)
}

func (payload snapshotImportPayload) validateSnapshot() (snapshotValidated, error) {
	var out snapshotValidated
	raw, err := json.Marshal(map[string]any{
		"expected_revision": 0,
		"nodes":             payload.Canvas.Nodes,
		"edges":             payload.Canvas.Edges,
		"groups":            payload.Canvas.Groups,
		"categories":        payload.Canvas.Categories,
	})
	if err != nil {
		return out, err
	}
	normalized, err := contracts.Canvas(raw)
	if err != nil {
		return out, snapshotAcceptedError("视觉画布结构无效")
	}
	var document struct {
		Nodes      json.RawMessage `json:"nodes"`
		Edges      json.RawMessage `json:"edges"`
		Groups     json.RawMessage `json:"groups"`
		Categories json.RawMessage `json:"categories"`
	}
	if json.Unmarshal(normalized, &document) != nil {
		return out, snapshotAcceptedError("视觉画布结构无效")
	}
	out.Nodes, out.Edges, out.Groups, out.Categories = document.Nodes, document.Edges, document.Groups, document.Categories
	var nodes []entityedit.Item
	if json.Unmarshal(out.Nodes, &nodes) != nil {
		return out, snapshotAcceptedError("视觉画布节点无效")
	}
	out.NodeKinds = map[string]string{}
	for _, node := range nodes {
		id := entityedit.ID(node)
		if id == "" || out.NodeKinds[id] != "" {
			return out, snapshotAcceptedError("视觉画布节点身份无效")
		}
		out.NodeKinds[id] = nodeStringValue(node, "kind")
	}
	if len(payload.PrevisScenes) > 100 {
		return out, snapshotAcceptedError("视觉项目快照的预演场景超过限制")
	}
	if len(payload.PrevisSceneIDs) != 0 && len(payload.PrevisSceneIDs) != len(payload.PrevisScenes) {
		return out, snapshotAcceptedError("预演场景标识与快照不一致")
	}
	sceneIDs := map[string]bool{}
	for _, id := range payload.PrevisSceneIDs {
		if id != "" && sceneIDs[id] {
			return out, snapshotAcceptedError("预演场景标识重复")
		}
		sceneIDs[id] = true
	}
	models := map[string]bool{}
	for _, record := range payload.Assets {
		if record.MIME == modelMIME && record.Kind == "document" {
			models[record.ID] = true
		}
	}
	for _, item := range payload.PrevisScenes {
		var value PrevisSceneInput
		if _, err := contracts.Read("PrevisSceneCreate", item); err != nil || json.Unmarshal(item, &value) != nil {
			return out, snapshotAcceptedError("视觉项目快照的预演场景无效")
		}
		scene, ids, err := value.validated()
		if err != nil {
			return out, snapshotAcceptedError("视觉项目快照的预演场景无效")
		}
		for _, id := range ids {
			if !models[id] {
				return out, snapshotAcceptedError("预演场景引用的项目模型不存在或类型不符")
			}
		}
		out.Scenes = append(out.Scenes, scene)
	}
	if len(payload.ProjectSettings) > 500 {
		return out, snapshotAcceptedError("项目设定数量超过限制")
	}
	settingIDs := map[string]bool{}
	for _, item := range payload.ProjectSettings {
		var value struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(item, &value) != nil || value.ID == "" || settingIDs[value.ID] {
			return out, snapshotAcceptedError("项目设定标识无效")
		}
		settingIDs[value.ID] = true
		if _, err := contracts.Read("ProjectSettingOut", json.RawMessage(item)); err != nil {
			return out, snapshotAcceptedError("项目设定结构无效")
		}
		out.Settings = append(out.Settings, item)
	}
	if payload.Script != nil {
		var episodes any
		if json.Unmarshal(payload.Script.Episodes, &episodes) != nil || payload.Script.Revision < 0 {
			return out, snapshotAcceptedError("剧本快照结构无效")
		}
		projected, err := projectScriptProjection(payload.Script.Episodes)
		if err != nil {
			return out, snapshotAcceptedError("剧本快照结构无效")
		}
		if _, err := contracts.Read("ScriptOut", map[string]any{"revision": payload.Script.Revision, "episodes": projected}); err != nil {
			return out, snapshotAcceptedError("剧本快照结构无效")
		}
	}
	if payload.Storyboard != nil {
		if payload.Storyboard.Revision < 0 {
			return out, snapshotAcceptedError("分镜快照结构无效")
		}
		if _, err := contracts.Read("StoryboardOut", map[string]any{"revision": payload.Storyboard.Revision, "shots": json.RawMessage(payload.Storyboard.Shots)}); err != nil {
			return out, snapshotAcceptedError("分镜快照结构无效")
		}
	}
	outputIDs := map[string]bool{}
	versions := map[string]bool{}
	for _, item := range payload.Outputs {
		var value snapshotOutput
		if json.Unmarshal(item, &value) != nil || value.ID == "" || outputIDs[value.ID] {
			return out, snapshotAcceptedError("节点输出历史无效")
		}
		kind, ok := out.NodeKinds[value.NodeID]
		if !ok || value.Version < 1 || kind != value.Kind || versions[value.NodeID+":"+itoa(value.Version)] {
			return out, snapshotAcceptedError("节点输出身份或版本无效")
		}
		if value.Kind == "text" {
			if value.Text == nil || len([]rune(*value.Text)) > 20000 || value.AssetID != nil {
				return out, snapshotAcceptedError("无效文本版本")
			}
		} else if value.AssetID == nil || *value.AssetID == "" {
			return out, snapshotAcceptedError("历史素材未包含在快照中")
		}
		if value.InspectionAsset != nil && (value.Kind != "video" || *value.InspectionAsset == "") {
			return out, snapshotAcceptedError("检查素材未包含在快照中")
		}
		if _, err := contracts.Read("VisualNodeOutputOut", json.RawMessage(item)); err != nil {
			return out, snapshotAcceptedError("节点输出历史无效")
		}
		outputIDs[value.ID] = true
		versions[value.NodeID+":"+itoa(value.Version)] = true
		out.Outputs = append(out.Outputs, item)
	}
	if len(payload.Acceptance) > 0 && string(payload.Acceptance) != "null" {
		var value map[string]any
		if json.Unmarshal(payload.Acceptance, &value) != nil {
			return out, snapshotAcceptedError("验收快照格式或引用无效")
		}
		out.Accepted = payload.Acceptance
	}
	return out, nil
}

func itoa(value int64) string { return strconv.FormatInt(value, 10) }

func projectScriptProjection(raw json.RawMessage) (json.RawMessage, error) {
	var list []map[string]any
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`[]`), nil
	}
	if json.Unmarshal(raw, &list) != nil {
		return nil, snapshotAcceptedError("剧本结构无效")
	}
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				blocks, _ := shot["blocks"].([]any)
				text := ""
				for _, rawBlock := range blocks {
					block, _ := rawBlock.(map[string]any)
					value, _ := block["text"].(string)
					separator, ok := block["separator"].(string)
					if !ok {
						separator = "\n\n"
					}
					text += value + separator
				}
				shot["text"] = text
			}
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func nodeStringValue(node entityedit.Item, key string) string {
	var value string
	_ = json.Unmarshal(node[key], &value)
	return value
}

func snapshotTime(raw string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999"} {
		if value, err := time.Parse(layout, raw); err == nil {
			return value.UTC().Format("2006-01-02T15:04:05.000000Z")
		}
	}
	return stamp()
}

func mapAsset(value any, mapping map[string]string) (any, error) {
	id, ok := value.(string)
	if !ok || id == "" {
		return value, nil
	}
	next, found := mapping[id]
	if !found {
		return nil, snapshotAcceptedError("视觉项目快照缺少已引用的素材")
	}
	return next, nil
}

func remapAnyList(value any, mapping map[string]string) (any, error) {
	list, ok := value.([]any)
	if !ok {
		return value, nil
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		next, err := mapAsset(item, mapping)
		if err != nil {
			return nil, err
		}
		out = append(out, next)
	}
	return out, nil
}

func remapAnyMap(value any, mapping map[string]string, prefix string) (any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return value, nil
	}
	out := map[string]any{}
	for key, item := range object {
		if id, ok := strings.CutPrefix(key, prefix); ok {
			if next, found := mapping[id]; found {
				out[prefix+next] = item
			}
			continue
		}
		out[key] = item
	}
	return out, nil
}

func remapSnapshotRefsAny(refs map[string]any, nodes, edges, outputs, assets map[string]string) error {
	for _, key := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
		if raw, ok := refs[key]; ok && raw != nil {
			next, err := mapAsset(raw, assets)
			if err != nil {
				return err
			}
			refs[key] = next
		}
	}
	for _, key := range []string{"reference_asset_ids", "audio_asset_ids", "video_asset_ids"} {
		if raw, ok := refs[key]; ok {
			next, err := remapAnyList(raw, assets)
			if err != nil {
				return err
			}
			refs[key] = next
		}
	}
	if _, ok := refs["design_references"]; ok {
		refs["design_references"] = []any{}
	}
	for _, key := range []string{"reference_subjects"} {
		if raw, ok := refs[key]; ok && raw != nil {
			next, err := remapAnyMap(raw, assets, "asset:")
			if err != nil {
				return err
			}
			next, err = remapAnyMap(next, edges, "edge:")
			if err != nil {
				return err
			}
			refs[key] = next
		}
	}
	if raw, ok := refs["reference_order"]; ok && raw != nil {
		list, _ := raw.([]any)
		next := make([]any, 0, len(list))
		for _, item := range list {
			key, _ := item.(string)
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
		refs["reference_order"] = next
	}
	if raw, ok := refs["prompt_reference_names"]; ok && raw != nil {
		if object, ok := raw.(map[string]any); ok {
			names := map[string]any{}
			for key, item := range object {
				if mapped, found := assets[key]; found {
					names[mapped] = item
				}
			}
			refs["prompt_reference_names"] = names
		}
	}
	if raw, ok := refs["incoming_edges"]; ok && raw != nil {
		list, _ := raw.([]any)
		for _, item := range list {
			edge, _ := item.(map[string]any)
			id, _ := edge["id"].(string)
			source, _ := edge["source_node_id"].(string)
			target, _ := edge["target_node_id"].(string)
			mappedEdge, foundEdge := edges[id]
			mappedSource, foundSource := nodes[source]
			mappedTarget, foundTarget := nodes[target]
			if !foundEdge || !foundSource || !foundTarget {
				return snapshotAcceptedError("历史输入引用的节点不存在")
			}
			edge["id"], edge["source_node_id"], edge["target_node_id"] = mappedEdge, mappedSource, mappedTarget
			if output, _ := edge["output_id"].(string); output != "" {
				next, found := outputs[output]
				if !found {
					return snapshotAcceptedError("历史输入引用的输出不存在")
				}
				edge["output_id"] = next
			}
		}
	}
	return nil
}

func remapSnapshotRevision(raw json.RawMessage, nodes, edges, outputs, assets map[string]string) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return raw, nil
	}
	var value map[string]any
	if json.Unmarshal(raw, &value) != nil {
		return nil, snapshotAcceptedError("输出输入版本无效")
	}
	value["id"] = uuid.NewString()
	draft, _ := value["draft"].(map[string]any)
	refs, _ := value["references"].(map[string]any)
	for _, object := range []map[string]any{draft, refs} {
		if object == nil {
			continue
		}
		if model, ok := object["model_id"].(string); ok && model != "" {
			object["model_id"] = nil
		}
		if err := remapSnapshotRefsAny(object, nodes, edges, outputs, assets); err != nil {
			return nil, err
		}
	}
	if raw, ok := value["resolved_inputs"]; ok {
		list, _ := raw.([]any)
		for _, item := range list {
			entry, _ := item.(map[string]any)
			if entry == nil {
				continue
			}
			if entry["asset_id"] != nil {
				next, err := mapAsset(entry["asset_id"], assets)
				if err != nil {
					return nil, err
				}
				entry["asset_id"] = next
			}
			for key, mapping := range map[string]map[string]string{"node_id": nodes, "edge_id": edges, "output_id": outputs} {
				if id, _ := entry[key].(string); id != "" {
					if next, found := mapping[id]; found {
						entry[key] = next
					} else {
						entry[key] = nil
					}
				}
			}
		}
	}
	out, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return out, nil
}
