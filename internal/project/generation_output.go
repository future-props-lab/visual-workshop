package project

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/google/uuid"
)

// NewGenerationOutputNode reuses the provider's placement rule. It supplies no
// authorization and does not modify the caller's original document.
func NewGenerationOutputNode(nodes []entityedit.Item, kind, title, task string) (entityedit.Item, error) {
	point, err := automaticNodePosition(nodes, kind, nodePoint{})
	if err != nil {
		return nil, err
	}
	node := entityedit.Item{}
	for key, value := range map[string]any{"id": uuid.NewString(), "kind": kind, "title": title, "position": point, "generation_task_id": task} {
		setNode(node, key, value)
	}
	return node, nil
}

// BindGenerationOutputInput implements Source bind_input_to_node without
// decoding arbitrary numbers. Batch children get distinct restored edge IDs;
// the original task's immutable input remains byte-for-byte untouched.
func BindGenerationOutputInput(raw json.RawMessage, node string) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`null`), nil
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return nil, canvasError("invalid_input_revision", "生成输入历史无效")
	}
	var refs map[string]json.RawMessage
	if json.Unmarshal(value["references"], &refs) != nil || refs == nil {
		return nil, canvasError("invalid_input_revision", "生成输入引用无效")
	}
	var edges []entityedit.Item
	if json.Unmarshal(refs["incoming_edges"], &edges) != nil {
		return nil, canvasError("invalid_input_revision", "生成输入连线无效")
	}
	replacements := map[string]string{}
	for _, edge := range edges {
		if nodeString(edge, "target_node_id") != node {
			id := uuid.NewString()
			replacements[entityedit.ID(edge)] = id
			setNode(edge, "id", id)
			setNode(edge, "target_node_id", node)
		}
	}
	if len(replacements) == 0 {
		return slices.Clone(raw), nil
	}
	value["id"], _ = json.Marshal(uuid.NewString())
	refs["incoming_edges"], _ = json.Marshal(edges)
	rewrite := func(data map[string]json.RawMessage) error {
		key := func(s string) string {
			if strings.HasPrefix(s, "edge:") {
				if r, ok := replacements[s[5:]]; ok {
					return "edge:" + r
				}
			}
			return s
		}
		if r := data["reference_order"]; len(r) > 0 && string(r) != "null" {
			var order []string
			if json.Unmarshal(r, &order) != nil {
				return canvasError("invalid_input_revision", "引用顺序无效")
			}
			for i, s := range order {
				order[i] = key(s)
			}
			data["reference_order"], _ = json.Marshal(order)
		}
		if r := data["reference_subjects"]; len(r) > 0 && string(r) != "null" {
			var subjects map[string]json.RawMessage
			if json.Unmarshal(r, &subjects) != nil {
				return canvasError("invalid_input_revision", "引用主体无效")
			}
			next := map[string]json.RawMessage{}
			for k, v := range subjects {
				next[key(k)] = v
			}
			data["reference_subjects"], _ = json.Marshal(next)
		}
		return nil
	}
	if err := rewrite(refs); err != nil {
		return nil, err
	}
	value["references"], _ = json.Marshal(refs)
	var draft map[string]json.RawMessage
	if json.Unmarshal(value["draft"], &draft) == nil && draft != nil {
		if err := rewrite(draft); err != nil {
			return nil, err
		}
		value["draft"], _ = json.Marshal(draft)
	}
	var inputs []entityedit.Item
	if r := value["resolved_inputs"]; len(r) > 0 {
		if json.Unmarshal(r, &inputs) != nil {
			return nil, canvasError("invalid_input_revision", "输入解析历史无效")
		}
		for _, item := range inputs {
			if id, ok := replacements[nodeString(item, "edge_id")]; ok {
				setNode(item, "edge_id", id)
			}
		}
		value["resolved_inputs"], _ = json.Marshal(inputs)
	}
	return json.Marshal(value)
}
