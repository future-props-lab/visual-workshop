package project

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// CopyWarning is the public design-copy warning shape.
type CopyWarning struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

const copySuffix = "（副本）"

// CopyTitle appends the copy suffix within the 120-character project title limit.
func CopyTitle(title string) string {
	limit := 120 - utf8.RuneCountInString(copySuffix)
	runes := []rune(title)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes) + copySuffix
}

type CopyCanvas struct {
	Nodes    json.RawMessage
	Edges    json.RawMessage
	Assets   []string
	Warnings []CopyWarning
}

func rawString(node entityedit.Item, key string) string {
	raw, ok := node[key]
	if !ok || len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func setRaw(node entityedit.Item, key string, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	node[key] = raw
}

// DesignCanvas applies the design-copy rules: input structure and inputs stay,
// generation results, approvals and task links are cleared. Generated nodes keep
// their draft references so the copied design can regenerate them.
func DesignCanvas(nodesRaw, edgesRaw json.RawMessage, generatedNodes, generatedAssets map[string]bool) (CopyCanvas, error) {
	var result CopyCanvas
	var nodes []entityedit.Item
	if len(nodesRaw) > 0 {
		if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
			return result, fault.New(422, "canvas_invalid", "项目画布结构无效")
		}
	}
	var edges []entityedit.Item
	if len(edgesRaw) > 0 {
		if err := json.Unmarshal(edgesRaw, &edges); err != nil {
			return result, fault.New(422, "canvas_invalid", "项目画布连线结构无效")
		}
	}
	used := map[string]bool{}
	changed := false
	for _, node := range nodes {
		id, kind := entityedit.ID(node), rawString(node, "kind")
		assetID := rawString(node, "asset_id")
		hasDraft := len(node["generation_draft"]) > 0 && !bytes.Equal(bytes.TrimSpace(node["generation_draft"]), []byte("null"))
		generator := hasDraft || generatedNodes[id] || rawString(node, "generation_task_id") != "" || rawString(node, "generation_batch_id") != "" || (assetID != "" && generatedAssets[assetID])
		if generator && kind != "text" {
			node["asset_id"] = json.RawMessage("null")
		} else if assetID != "" {
			used[assetID] = true
		}
		setRaw(node, "approved", false)
		setRaw(node, "final_output_id", nil)
		setRaw(node, "final_version", nil)
		setRaw(node, "output_sequence", 0)
		if _, ok := node["generation_task_id"]; ok {
			node["generation_task_id"] = json.RawMessage("null")
		}
		if _, ok := node["generation_batch_id"]; ok {
			node["generation_batch_id"] = json.RawMessage("null")
		}
		references, err := draftCanvasAssets(kind, node["generation_draft"])
		if err != nil {
			return result, err
		}
		for _, reference := range references {
			used[reference.ID] = true
		}
		followDraftEdges(node, &changed)
	}
	for _, edge := range edges {
		followNode(edge, &changed)
	}
	result.Assets = make([]string, 0, len(used))
	for id := range used {
		result.Assets = append(result.Assets, id)
	}
	slices.Sort(result.Assets)
	result.Nodes, _ = json.Marshal(nodes)
	if len(result.Nodes) == 0 {
		result.Nodes = json.RawMessage("[]")
	}
	result.Edges, _ = json.Marshal(edges)
	if len(result.Edges) == 0 {
		result.Edges = json.RawMessage("[]")
	}
	if changed {
		result.Warnings = append(result.Warnings, CopyWarning{
			Code:    "design_bindings_follow_nodes",
			Field:   "canvas.edges",
			Message: "固定版本引用已改为跟随节点；生成节点需要重新生成。",
		})
	}
	return result, nil
}

func followNode(edge entityedit.Item, changed *bool) {
	if rawString(edge, "binding") != "fixed" {
		return
	}
	setRaw(edge, "binding", "final")
	setRaw(edge, "output_id", nil)
	*changed = true
}

// followDraftEdges converts fixed bindings inside generation input versions so a
// duplicated design follows the node again instead of pinning the source output.
func followDraftEdges(node entityedit.Item, changed *bool) {
	draft, err := canvasAssetObject(node["generation_draft"])
	if err != nil || draft == nil {
		return
	}
	versions := []map[string]json.RawMessage{draft}
	if raw, ok := draft["prompt_versions"]; ok {
		var prompts []map[string]json.RawMessage
		if json.Unmarshal(raw, &prompts) == nil {
			for _, prompt := range prompts {
				if prompt == nil {
					continue
				}
				var refs map[string]json.RawMessage
				if json.Unmarshal(prompt["references"], &refs) == nil && refs != nil {
					versions = append(versions, refs)
				}
			}
		}
	}
	for _, refs := range versions {
		raw, ok := refs["incoming_edges"]
		if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			continue
		}
		var edges []entityedit.Item
		if json.Unmarshal(raw, &edges) != nil {
			continue
		}
		for _, edge := range edges {
			followNode(edge, changed)
		}
		refs["incoming_edges"], _ = json.Marshal(edges)
	}
	node["generation_draft"], _ = json.Marshal(draft)
}

func remapReferenceMap(refs map[string]json.RawMessage, mapping map[string]string) {
	for _, field := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
		old := rawString(entityedit.Item(refs), field)
		if old == "" {
			continue
		}
		if next, ok := mapping[old]; ok {
			setRaw(entityedit.Item(refs), field, next)
		}
	}
	for _, field := range []string{"reference_asset_ids", "audio_asset_ids", "video_asset_ids"} {
		raw := refs[field]
		if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			continue
		}
		var ids []string
		if json.Unmarshal(raw, &ids) != nil {
			continue
		}
		for index, id := range ids {
			if next, ok := mapping[id]; ok {
				ids[index] = next
			}
		}
		raw, _ = json.Marshal(ids)
		refs[field] = raw
	}
	if raw, ok := refs["design_references"]; ok && len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		var list []map[string]json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			for _, item := range list {
				if old := rawString(entityedit.Item(item), "asset_id"); old != "" {
					if next, ok := mapping[old]; ok {
						setRaw(entityedit.Item(item), "asset_id", next)
					}
				}
			}
			refs["design_references"], _ = json.Marshal(list)
		}
	}
	for _, field := range []string{"reference_subjects"} {
		raw, ok := refs[field]
		if !ok || len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			continue
		}
		var value map[string]json.RawMessage
		if json.Unmarshal(raw, &value) != nil {
			continue
		}
		next := map[string]json.RawMessage{}
		for key, item := range value {
			if id, isAsset := strings.CutPrefix(key, "asset:"); isAsset {
				if mapped, ok := mapping[id]; ok {
					next["asset:"+mapped] = item
				}
				continue
			}
			next[key] = item
		}
		refs[field], _ = json.Marshal(next)
	}
	if raw, ok := refs["reference_order"]; ok && len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		var order []string
		if json.Unmarshal(raw, &order) == nil {
			next := make([]string, 0, len(order))
			for _, key := range order {
				if id, isAsset := strings.CutPrefix(key, "asset:"); isAsset {
					if mapped, ok := mapping[id]; ok {
						next = append(next, "asset:"+mapped)
					}
					continue
				}
				next = append(next, key)
			}
			refs["reference_order"], _ = json.Marshal(next)
		}
	}
	if raw, ok := refs["prompt_reference_names"]; ok && len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		var names map[string]json.RawMessage
		if json.Unmarshal(raw, &names) == nil {
			next := map[string]json.RawMessage{}
			for id, name := range names {
				if mapped, ok := mapping[id]; ok {
					next[mapped] = name
				}
			}
			refs["prompt_reference_names"], _ = json.Marshal(next)
		}
	}
}

// RemapCanvasAssets rewrites only asset identities; node, edge and group
// identities stay stable inside the copied project.
func RemapCanvasAssets(nodesRaw, edgesRaw json.RawMessage, mapping map[string]string) (json.RawMessage, json.RawMessage, error) {
	var nodes []entityedit.Item
	if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
		return nil, nil, fault.New(422, "canvas_invalid", "项目画布结构无效")
	}
	var edges []entityedit.Item
	if len(edgesRaw) > 0 {
		if err := json.Unmarshal(edgesRaw, &edges); err != nil {
			return nil, nil, fault.New(422, "canvas_invalid", "项目画布连线结构无效")
		}
	}
	for _, node := range nodes {
		if old := rawString(node, "asset_id"); old != "" {
			if next, ok := mapping[old]; ok {
				setRaw(node, "asset_id", next)
			}
		}
		draft, err := canvasAssetObject(node["generation_draft"])
		if err != nil || draft == nil {
			continue
		}
		remapReferenceMap(draft, mapping)
		if versions, ok := draft["prompt_versions"]; ok {
			var list []map[string]json.RawMessage
			if json.Unmarshal(versions, &list) == nil {
				for _, version := range list {
					var references map[string]json.RawMessage
					if json.Unmarshal(version["references"], &references) == nil && references != nil {
						remapReferenceMap(references, mapping)
						version["references"], _ = json.Marshal(references)
					}
				}
				draft["prompt_versions"], _ = json.Marshal(list)
			}
		}
		node["generation_draft"], _ = json.Marshal(draft)
	}
	nodesOut, err := json.Marshal(nodes)
	if err != nil {
		return nil, nil, err
	}
	edgesOut, err := json.Marshal(edges)
	if err != nil {
		return nil, nil, err
	}
	return nodesOut, edgesOut, nil
}

const sceneModelPrefix = "assets/project-models/"

func sceneModelID(document map[string]any) []string {
	out := []string{}
	objects, _ := document["objects"].([]any)
	for _, raw := range objects {
		object, _ := raw.(map[string]any)
		asset, _ := object["asset"].(map[string]any)
		path, _ := asset["path"].(string)
		if strings.HasPrefix(path, sceneModelPrefix) && strings.HasSuffix(path, ".glb") {
			id := strings.TrimSuffix(strings.TrimPrefix(path, sceneModelPrefix), ".glb")
			if id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

// SceneAssets lists model inputs referenced by a previs scene document.
func SceneAssets(document json.RawMessage) []string {
	var value map[string]any
	if len(document) == 0 || json.Unmarshal(document, &value) != nil {
		return nil
	}
	return sceneModelID(value)
}

// RemapSceneModels follows the source model files into the copied project.
func RemapSceneModels(document json.RawMessage, mapping map[string]string) json.RawMessage {
	if len(mapping) == 0 {
		return document
	}
	var value map[string]any
	if len(document) == 0 || json.Unmarshal(document, &value) != nil {
		return document
	}
	objects, _ := value["objects"].([]any)
	for _, raw := range objects {
		object, _ := raw.(map[string]any)
		asset, _ := object["asset"].(map[string]any)
		path, _ := asset["path"].(string)
		if !strings.HasPrefix(path, sceneModelPrefix) {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(path, sceneModelPrefix), ".glb")
		if next, ok := mapping[id]; ok {
			asset["path"] = sceneModelPrefix + next + ".glb"
			asset["id"] = "project-model-" + next
		}
	}
	out, err := json.Marshal(value)
	if err != nil {
		return document
	}
	return out
}

func remapStringList(list any, mapping map[string]string) {
	ids, ok := list.([]any)
	if !ok {
		return
	}
	for index, raw := range ids {
		id, _ := raw.(string)
		if next, ok := mapping[id]; ok {
			ids[index] = next
		}
	}
}

// RemapScriptSettings rewrites project-setting references inside the stored
// episode JSON. Account design-card bindings stay on the original cards.
func RemapScriptSettings(episodes json.RawMessage, mapping map[string]string) json.RawMessage {
	if len(mapping) == 0 || len(episodes) == 0 {
		return episodes
	}
	var root any
	if json.Unmarshal(episodes, &root) != nil {
		return episodes
	}
	episodeList, ok := root.([]any)
	if object, isObject := root.(map[string]any); isObject {
		episodeList, _ = object["episodes"].([]any)
	}
	if !ok && episodeList == nil {
		return episodes
	}
	for _, rawEpisode := range episodeList {
		episode, _ := rawEpisode.(map[string]any)
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			for _, rawShot := range scene["shots"].([]any) {
				shot, _ := rawShot.(map[string]any)
				remapStringList(shot["setting_ids"], mapping)
				blocks, _ := shot["blocks"].([]any)
				for _, rawBlock := range blocks {
					block, _ := rawBlock.(map[string]any)
					if id, _ := block["speaker_setting_id"].(string); id != "" {
						if next, ok := mapping[id]; ok {
							block["speaker_setting_id"] = next
						}
					}
					mentions, _ := block["mentions"].([]any)
					for _, rawMention := range mentions {
						mention, _ := rawMention.(map[string]any)
						if id, _ := mention["setting_id"].(string); id != "" {
							if next, ok := mapping[id]; ok {
								mention["setting_id"] = next
							}
						}
					}
				}
			}
		}
	}
	out, err := json.Marshal(root)
	if err != nil {
		return episodes
	}
	return out
}

// RemapStoryboard follows copied scenes and resets scene revisions.
func RemapStoryboard(shots json.RawMessage, mapping map[string]string) json.RawMessage {
	if len(shots) == 0 {
		return shots
	}
	var value []map[string]any
	if json.Unmarshal(shots, &value) != nil {
		return shots
	}
	for _, shot := range value {
		previs, _ := shot["previs"].(map[string]any)
		if previs == nil {
			continue
		}
		id, _ := previs["scene_id"].(string)
		if next, ok := mapping[id]; ok {
			previs["scene_id"] = next
			previs["stage_revision"] = 0
		}
	}
	out, err := json.Marshal(value)
	if err != nil {
		return shots
	}
	return out
}

func remapLinks(value json.RawMessage, mapping map[string]string) json.RawMessage {
	if len(mapping) == 0 || len(value) == 0 {
		return value
	}
	var list []map[string]any
	if json.Unmarshal(value, &list) != nil {
		return value
	}
	for _, item := range list {
		if id, _ := item["previs_scene_id"].(string); id != "" {
			if next, ok := mapping[id]; ok {
				item["previs_scene_id"] = next
			}
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		return value
	}
	return out
}

// RemapCreationLinks follows copied previs scenes.
func RemapCreationLinks(scenes, objects json.RawMessage, mapping map[string]string) (json.RawMessage, json.RawMessage) {
	return remapLinks(scenes, mapping), remapLinks(objects, mapping)
}

// RemapAcceptanceDocument follows copied input assets. Node identities stay
// stable, so the design copy keeps its criteria and standard history.
func RemapAcceptanceDocument(document json.RawMessage, mapping map[string]string) json.RawMessage {
	if len(mapping) == 0 || len(document) == 0 {
		return document
	}
	var value map[string]any
	if json.Unmarshal(document, &value) != nil {
		return document
	}
	criteria, _ := value["criteria"].([]any)
	for _, raw := range criteria {
		criterion, _ := raw.(map[string]any)
		remapStringList(criterion["reference_asset_ids"], mapping)
	}
	out, err := json.Marshal(value)
	if err != nil {
		return document
	}
	return out
}

// AcceptanceAssets lists input materials referenced by one accepted document.
func AcceptanceAssets(document json.RawMessage) []string {
	if len(document) == 0 {
		return nil
	}
	var value map[string]any
	if json.Unmarshal(document, &value) != nil {
		return nil
	}
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range value["criteria"].([]any) {
		criterion, _ := raw.(map[string]any)
		ids, _ := criterion["reference_asset_ids"].([]any)
		for _, item := range ids {
			id, _ := item.(string)
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}
