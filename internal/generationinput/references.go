package generationinput

import (
	"encoding/json"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

type Canvas struct {
	ProjectID string            `json:"project_id"`
	Revision  int64             `json:"revision"`
	Nodes     []entityedit.Item `json:"nodes"`
	Edges     []entityedit.Item `json:"edges"`
}
type Output struct {
	ProjectID string  `json:"project_id"`
	NodeID    string  `json:"node_id"`
	Version   int64   `json:"version"`
	AssetID   *string `json:"asset_id"`
	Text      *string `json:"text"`
}
type DesignFacts struct {
	ProjectID string `json:"project_id"`
	NodeID    string `json:"node_id"`
	Checked   bool   `json:"checked"`
	Allowed   bool   `json:"allowed"`
}
type Facts struct {
	ProjectID string            `json:"project_id"`
	Canvas    *Canvas           `json:"canvas"`
	Outputs   map[string]Output `json:"outputs"`
	Design    DesignFacts       `json:"design"`
}
type ReferenceRules struct {
	FrameConstraints    bool `json:"frame_constraints"`
	FrameReferenceSlots bool `json:"frame_reference_slots"`
	SupportsSubject     bool `json:"supports_subject"`
}

func DefaultRules() ReferenceRules { return ReferenceRules{FrameConstraints: true} }

type Input struct {
	EdgeID   string  `json:"edge_id"`
	NodeID   string  `json:"node_id"`
	Binding  string  `json:"binding"`
	Purpose  string  `json:"purpose"`
	OutputID *string `json:"output_id"`
	Version  *int64  `json:"version"`
	AssetID  *string `json:"asset_id"`
	Text     *string `json:"text"`
}
type Resolved struct {
	Request         Request           `json:"request"`
	SubmittedFields []string          `json:"submitted_fields"`
	Titles          map[string]string `json:"titles"`
	Inputs          []Input           `json:"inputs"`
}

func outputError(code, text string, status int) error { return fault.New(status, code, text) }
func nodeText(node entityedit.Item, key string) string {
	var v string
	_ = json.Unmarshal(node[key], &v)
	return v
}
func nodeOptional(node entityedit.Item, key string) *string {
	raw := node[key]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return &s
}
func copyText(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
func truth(s *string) bool { return s != nil && *s != "" }
func stringsOf(values []any) []string {
	out := []string{}
	for _, v := range values {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}
func unique(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range values {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
func valuesOf(values []string) []any {
	out := []any{}
	for _, s := range values {
		out = append(out, s)
	}
	return out
}
func draftObject(node entityedit.Item) map[string]any {
	m, _ := decode(node["generation_draft"])
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Resolve consumes transaction-consistent facts supplied by the application.
// No DB/Core/model lookup occurs here. Design authorization must be explicitly
// checked for this project/target; the zero value never counts as permission.
func Resolve(request Request, facts Facts, rules ReferenceRules) (Resolved, error) {
	normalized, err := Normalize(request.Arguments)
	if err != nil {
		return Resolved{}, err
	}
	payload, _ := decode(normalized.Arguments)
	kind := stringValue(payload, "kind")
	result := Resolved{Request: Request{append(json.RawMessage{}, normalized.Arguments...), append([]string{}, request.ExplicitFields...), append([]string{}, request.WorkflowFields...)}, SubmittedFields: append([]string{}, request.ExplicitFields...), Titles: map[string]string{}, Inputs: []Input{}}
	targetID := stringValue(payload, "canvas_node_id")
	if payload["canvas_node_id"] == nil {
		return result, nil
	}
	canvas := facts.Canvas
	if canvas == nil {
		return Resolved{}, outputError("canvas_not_found", "项目画布不存在", 404)
	}
	if facts.ProjectID == "" || canvas.ProjectID != facts.ProjectID {
		return Resolved{}, outputError("canvas_scope_mismatch", "画布不属于当前项目", 409)
	}
	revision := payload["expected_canvas_revision"].(json.Number)
	if revision.String() != json.Number(jsonInt(canvas.Revision)).String() {
		return Resolved{}, outputError("canvas_revision_conflict", "画布已变化，请刷新后重试", 409)
	}
	nodes := map[string]entityedit.Item{}
	for _, node := range canvas.Nodes {
		nodes[nodeText(node, "id")] = node
	}
	target := nodes[targetID]
	if target == nil || nodeText(target, "kind") != kind {
		return Resolved{}, outputError("canvas_kind_mismatch", "生成节点不存在或类型不匹配", 422)
	}
	if !facts.Design.Checked || facts.Design.ProjectID != facts.ProjectID || facts.Design.NodeID != targetID {
		return Resolved{}, outputError("design_check_required", "需要当前项目与目标节点的设定核对事实", 503)
	}
	if !facts.Design.Allowed {
		return Resolved{}, outputError("project_card_required", "参考设定尚未收录到当前项目或已失效", 422)
	}
	if w, ok := payload["workflow_parameters"].(map[string]any); ok {
		limited := map[string]any{}
		for _, key := range request.WorkflowFields {
			if v, ok := w[key]; ok {
				limited[key] = v
			}
		}
		payload["workflow_parameters"] = limited
	}
	linked := map[string][]string{"image": {}, "video": {}, "audio": {}}
	contexts := []string{}
	for _, edge := range canvas.Edges {
		if nodeText(edge, "target_node_id") != targetID {
			continue
		}
		sourceID := nodeText(edge, "source_node_id")
		source := nodes[sourceID]
		if source == nil {
			return Resolved{}, outputError("invalid_output", "输入上游节点不存在", 422)
		}
		binding := nodeText(edge, "binding")
		if binding == "" {
			binding = "final"
		}
		purpose := nodeText(edge, "purpose")
		if purpose == "" {
			purpose = "reference"
		}
		outputID := nodeOptional(source, "final_output_id")
		if binding == "fixed" {
			outputID = nodeOptional(edge, "output_id")
		}
		var out *Output
		if truth(outputID) {
			value, exists := facts.Outputs[*outputID]
			if !exists {
				return Resolved{}, outputError("upstream_output_missing", "引用的输出版本不存在", 409)
			}
			if value.ProjectID != facts.ProjectID || value.NodeID != sourceID {
				return Resolved{}, outputError("invalid_output", "输入版本不属于上游节点", 422)
			}
			out = &value
		}
		assetID := nodeOptional(source, "asset_id")
		var text *string
		var version *int64
		if out != nil {
			assetID = copyText(out.AssetID)
			text = copyText(out.Text)
			v := out.Version
			version = &v
		}
		// Participation is per request. Keep the edge and its source untouched,
		// but do not re-add a user-excluded or unsupported material from canvas.
		if truth(assetID) {
			excluded := false
			for _, id := range stringsOf(array(payload, "omitted_asset_ids")) {
				if id == *assetID {
					excluded = true
					break
				}
			}
			if excluded {
				continue
			}
		}
		sourceKind := nodeText(source, "kind")
		if sourceKind == "text" {
			if !truth(text) {
				return Resolved{}, outputError("upstream_asset_pending", "上游文本尚无输出", 409)
			}
			contexts = append(contexts, "【"+nodeText(source, "title")+"】\n"+*text)
		} else if !truth(assetID) {
			return Resolved{}, outputError("upstream_asset_pending", "上游节点正在等待素材", 409)
		} else if kind == "video" && rules.FrameConstraints && (purpose == "first_frame" || purpose == "last_frame") {
			if sourceKind != "image" {
				return Resolved{}, outputError("invalid_output", "首尾帧输入必须是图片", 422)
			}
			field := purpose + "_asset_id"
			if existing := stringValue(payload, field); existing != "" && existing != *assetID {
				return Resolved{}, outputError("invalid_output", "首尾帧输入不能重复", 422)
			}
			payload[field] = *assetID
		} else {
			if _, known := linked[sourceKind]; !known {
				return Resolved{}, outputError("invalid_output", "输入上游节点类型无效", 422)
			}
			linked[sourceKind] = append(linked[sourceKind], *assetID)
		}
		if truth(assetID) {
			result.Titles[*assetID] = nodeText(source, "title")
		}
		if sourceKind != "text" {
			text = nil
		}
		result.Inputs = append(result.Inputs, Input{nodeText(edge, "id"), sourceID, binding, purpose, copyText(outputID), version, copyText(assetID), text})
	}
	if len(contexts) > 0 {
		payload["prompt"] = textutil.Trim(strings.Join(append([]string{stringValue(payload, "prompt")}, contexts...), "\n\n"))
	}
	switch kind {
	case "image":
		refs := stringsOf(array(payload, "reference_asset_ids"))
		if single := stringValue(payload, "reference_asset_id"); single != "" {
			refs = append(refs, single)
		}
		payload["reference_asset_ids"] = valuesOf(unique(append(refs, linked["image"]...)))
		payload["reference_asset_id"] = nil
	case "audio":
		payload["reference_asset_ids"] = valuesOf(unique(append(stringsOf(array(payload, "reference_asset_ids")), linked["audio"]...)))
	case "video":
		for k, field := range map[string]string{"image": "reference_asset_ids", "video": "video_asset_ids", "audio": "audio_asset_ids"} {
			payload[field] = valuesOf(unique(append(stringsOf(array(payload, field)), linked[k]...)))
		}
		if rules.FrameReferenceSlots {
			first, last := stringValue(payload, "first_frame_asset_id"), stringValue(payload, "last_frame_asset_id")
			remaining := []string{}
			for _, id := range stringsOf(array(payload, "reference_asset_ids")) {
				if id != first && id != last {
					remaining = append(remaining, id)
				}
			}
			for _, key := range []string{"first_frame_asset_id", "last_frame_asset_id"} {
				if stringValue(payload, key) == "" && len(remaining) > 0 {
					payload[key] = remaining[0]
					remaining = remaining[1:]
				}
			}
			if len(remaining) > 0 {
				return Resolved{}, outputError("invalid_output", "首尾帧工作流最多接受两张图片", 422)
			}
			payload["reference_asset_ids"] = []any{}
		}
		if stringValue(payload, "first_frame_asset_id") != "" || stringValue(payload, "last_frame_asset_id") != "" {
			payload["mode"] = "frames"
		} else if len(array(payload, "reference_asset_ids"))+len(array(payload, "video_asset_ids"))+len(array(payload, "audio_asset_ids")) > 0 {
			payload["mode"] = "reference"
		} else if stringValue(payload, "mode") == "reference" {
			return Resolved{}, outputError("invalid_reference", "参考素材模式至少需要一个素材", 422)
		}
	}
	draft := draftObject(target)
	if kind == "video" {
		payload["reference_asset_ids"] = valuesOf(orderReferences(draft["reference_order"], stringsOf(array(payload, "reference_asset_ids")), result.Inputs))
	}
	if subjects, present := draft["reference_subjects"]; rules.SupportsSubject && present && subjects != nil {
		w, _ := payload["workflow_parameters"].(map[string]any)
		if w == nil {
			w = map[string]any{}
		}
		w["video_subject_to_replace"] = compileSubjects(subjects, stringsOf(array(payload, "reference_asset_ids")), result.Inputs)
		payload["workflow_parameters"] = w
	}
	if own := nodeText(target, "asset_id"); own != "" {
		for _, key := range []string{"reference_asset_ids", "video_asset_ids", "audio_asset_ids"} {
			for _, id := range stringsOf(array(payload, key)) {
				if id == own {
					return Resolved{}, outputError("self_asset_reference", "素材不能引用自身", 422)
				}
			}
		}
		for _, key := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
			if stringValue(payload, key) == own {
				return Resolved{}, outputError("self_asset_reference", "素材不能引用自身", 422)
			}
		}
	}
	raw, _ := json.Marshal(payload)
	result.Request, err = Normalize(raw)
	if err != nil {
		return Resolved{}, err
	}
	return result, nil
}
