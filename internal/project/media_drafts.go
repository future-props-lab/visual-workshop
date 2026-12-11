package project

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

var subjectIdentity = regexp.MustCompile(`^(asset|edge):[A-Za-z0-9_-]{1,100}$`)
var subjectText = regexp.MustCompile(`^[-A-Za-z0-9 ']+$`)
var subjectLetter = regexp.MustCompile(`[A-Za-z]`)

// NormalizeMediaDraft applies the provider's embedded fields and pure prompt/
// reference rules. It only normalizes values; it never resolves a model or runs
// generation. Input-version merge retains the original fields-set separately.
func NormalizeMediaDraft(kind string, raw json.RawMessage) (json.RawMessage, error) {
	fields, err := canvasAssetObject(raw)
	if err != nil || fields == nil {
		return nil, canvasError("invalid_input_version", "需要媒体输入对象")
	}
	_, versionsSupplied := fields["prompt_versions"]
	_, activeSupplied := fields["active_prompt_version_id"]
	if versionsSupplied != activeSupplied {
		return nil, canvasError("invalid_input_version", "版本列表与当前版本必须同时提供")
	}
	if !versionsSupplied {
		prompt := ""
		if value, ok := fields["prompt"]; ok {
			if json.Unmarshal(value, &prompt) != nil {
				return nil, canvasError("invalid_input_version", "提示词无效")
			}
		}
		fields["prompt_versions"], _ = json.Marshal([]map[string]string{{"id": "v1", "name": "v1", "prompt": prompt}})
		fields["active_prompt_version_id"] = json.RawMessage(`"v1"`)
	}
	namesRaw := fields["prompt_reference_names"]
	candidate, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	normalized, err := contracts.MediaDraft(kind, candidate)
	if err != nil {
		return nil, err
	}
	var draft entityedit.Item
	if json.Unmarshal(normalized, &draft) != nil {
		return nil, canvasError("invalid_input_version", "媒体输入无效")
	}
	var versions []entityedit.Item
	if json.Unmarshal(draft["prompt_versions"], &versions) != nil {
		return nil, canvasError("invalid_input_version", "版本列表无效")
	}
	ids := map[string]bool{}
	active := nodeString(draft, "active_prompt_version_id")
	found := false
	for _, version := range versions {
		id := textutil.Trim(nodeString(version, "id"))
		name := textutil.Trim(nodeString(version, "name"))
		if id == "" || name == "" || ids[id] {
			return nil, canvasError("invalid_input_version", "版本标识、名称为空或重复")
		}
		ids[id] = true
		setNode(version, "id", id)
		setNode(version, "name", name)
		if id == active {
			found = true
			if nodeString(version, "prompt") != nodeString(draft, "prompt") {
				return nil, canvasError("invalid_input_version", "提示词与当前版本不一致")
			}
		}
		if value := version["references"]; len(value) > 0 && string(value) != "null" {
			references, err := NormalizeInputReferences(value)
			if err != nil {
				return nil, err
			}
			version["references"] = references
		}
	}
	if !found {
		return nil, canvasError("invalid_input_version", "当前版本不存在")
	}
	setNode(draft, "prompt_versions", versions)
	if kind == "image" || kind == "video" {
		names, err := cleanPromptReferenceNames(namesRaw)
		if err != nil {
			return nil, err
		}
		setNode(draft, "prompt_reference_names", names)
	}
	if kind == "video" || kind == "audio" {
		fields := []string{"reference_asset_ids"}
		if kind == "video" {
			fields = append(fields, "audio_asset_ids", "video_asset_ids")
		}
		for _, field := range fields {
			var values []string
			if json.Unmarshal(draft[field], &values) != nil {
				return nil, canvasError("invalid_input_version", "参考素材列表无效")
			}
			seen := map[string]bool{}
			for _, value := range values {
				if seen[value] {
					return nil, canvasError("invalid_input_version", "同类参考素材重复")
				}
				seen[value] = true
			}
		}
	}
	if kind == "video" {
		if err = validateVideoDraft(draft); err != nil {
			return nil, err
		}
	}
	return json.Marshal(draft)
}
func cleanPromptReferenceNames(raw json.RawMessage) (map[string]string, error) {
	result := map[string]string{}
	if len(raw) == 0 {
		return result, nil
	}
	// json.loads keeps the first occurrence's position and the last value for an
	// exact duplicate key. Trimming collisions must then follow that same order.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, canvasError("invalid_input_version", "参考名称不是对象")
	}
	order := []string{}
	values := map[string]string{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, canvasError("invalid_input_version", "参考名称标识无效")
		}
		var value string
		if decoder.Decode(&value) != nil {
			return nil, canvasError("invalid_input_version", "参考名称无效")
		}
		if _, exists := values[name]; !exists {
			order = append(order, name)
		}
		values[name] = value
	}
	if _, err = decoder.Token(); err != nil {
		return nil, err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return nil, canvasError("invalid_input_version", "参考名称包含多余值")
	}
	for _, id := range order {
		name := textutil.Trim(values[id])
		identity := textutil.Trim(id)
		if identity == "" || utf8.RuneCountInString(identity) > 128 || name == "" || utf8.RuneCountInString(name) > 255 {
			return nil, canvasError("invalid_input_version", "参考名称或标识无效")
		}
		result[identity] = name
	}
	return result, nil
}
func validateVideoDraft(draft entityedit.Item) error {
	var references []string
	_ = json.Unmarshal(draft["reference_asset_ids"], &references)
	allowed := map[string]bool{}
	for _, id := range references {
		allowed[id] = true
	}
	var design []entityedit.Item
	if json.Unmarshal(draft["design_references"], &design) != nil {
		return canvasError("invalid_input_version", "设定参考无效")
	}
	seen := map[string]bool{}
	for _, ref := range design {
		id := nodeString(ref, "asset_id")
		if seen[id] || !allowed[id] {
			return canvasError("invalid_input_version", "设定参考须对应唯一参考图")
		}
		seen[id] = true
	}
	first := draft["first_frame_asset_id"]
	if string(first) != "null" && string(draft["last_frame_asset_id"]) != "null" && nodeString(draft, "first_frame_asset_id") == nodeString(draft, "last_frame_asset_id") {
		return canvasError("invalid_input_version", "首尾帧不能相同")
	}
	var subjects map[string]string
	if json.Unmarshal(draft["reference_subjects"], &subjects) != nil {
		return canvasError("invalid_input_version", "追踪对象无效")
	}
	for key, value := range subjects {
		value = textutil.Trim(value)
		if !subjectIdentity.MatchString(key) || utf8.RuneCountInString(value) > 160 || !subjectText.MatchString(value) || !subjectLetter.MatchString(value) {
			return canvasError("invalid_input_version", "追踪对象标识或英文名称无效")
		}
		subjects[key] = value
	}
	if subjects != nil {
		setNode(draft, "reference_subjects", subjects)
	}
	var order []string
	if json.Unmarshal(draft["reference_order"], &order) != nil {
		return canvasError("invalid_input_version", "参考顺序无效")
	}
	ordered := map[string]bool{}
	for _, key := range order {
		if ordered[key] || !subjectIdentity.MatchString(key) {
			return canvasError("invalid_input_version", "参考顺序重复或标识无效")
		}
		ordered[key] = true
	}
	return nil
}
