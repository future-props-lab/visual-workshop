package project

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/google/uuid"
)

type GenerationCanvasInput struct {
	Kind, NodeID     string
	ExpectedRevision int64
	BatchID          string
	TaskIDs          []string
	GridOutput       string
}

// AttachGenerationCanvas changes no storage or original. The owner must commit
// this candidate and all task-to-node bindings in the same checked transaction.
func AttachGenerationCanvas(current Canvas, in GenerationCanvasInput) (Canvas, map[string]string, error) {
	bindings := map[string]string{}
	if in.NodeID == "" {
		return current, bindings, nil
	}
	if current.Revision != in.ExpectedRevision {
		return Canvas{}, nil, fault.New(409, "canvas_revision_conflict", "画布已变化，请刷新后重试")
	}
	if len(in.TaskIDs) < 1 || in.BatchID == "" && len(in.TaskIDs) != 1 || in.BatchID != "" && (!slices.Contains([]int{4, 9}, len(in.TaskIDs)) || in.Kind != "image" || !slices.Contains([]string{"nodes", "composite"}, in.GridOutput)) {
		return Canvas{}, nil, canvasError("invalid_generation_binding", "生成节点绑定无效")
	}
	seen := map[string]bool{}
	for _, id := range in.TaskIDs {
		if id == "" || seen[id] {
			return Canvas{}, nil, canvasError("invalid_generation_binding", "生成任务编号无效")
		}
		seen[id] = true
	}
	var nodes []entityedit.Item
	if json.Unmarshal(current.Nodes, &nodes) != nil {
		return Canvas{}, nil, fault.New(503, "invalid_canvas", "原画布无法读取")
	}
	var root entityedit.Item
	for _, node := range nodes {
		if entityedit.ID(node) == in.NodeID {
			root = node
			break
		}
	}
	if root == nil {
		return Canvas{}, nil, fault.New(404, "canvas_node_not_found", "画布节点不存在")
	}
	if nodeString(root, "kind") != in.Kind {
		return Canvas{}, nil, canvasError("canvas_kind_mismatch", "画布节点类型与生成任务不匹配")
	}
	if in.BatchID == "" {
		setNode(root, "generation_task_id", in.TaskIDs[0])
		bindings[in.TaskIDs[0]] = in.NodeID
	} else {
		setNode(root, "generation_batch_id", in.BatchID)
		if in.GridOutput == "composite" {
			root["generation_task_id"] = json.RawMessage(`null`)
		} else {
			setNode(root, "generation_task_id", in.TaskIDs[0])
			bindings[in.TaskIDs[0]] = in.NodeID
			var origin nodePoint
			if json.Unmarshal(root["position"], &origin) != nil {
				return Canvas{}, nil, canvasError("invalid_node_position", "节点位置无效")
			}
			side := 2
			if len(in.TaskIDs) == 9 {
				side = 3
			}
			title := nodeString(root, "title")
			if title == "" {
				title = "图片"
			}
			for index, task := range in.TaskIDs[1:] {
				i := index + 1
				point, err := automaticNodePosition(nodes, "image", nodePoint{origin.X + float64(i%side)*(320+placementGap), origin.Y + float64(i/side)*(214+placementGap)})
				if err != nil {
					return Canvas{}, nil, err
				}
				child := entityedit.Item{"category_id": slices.Clone(root["category_id"]), "group": slices.Clone(root["group"]), "tags": slices.Clone(root["tags"]), "asset_id": json.RawMessage(`null`)}
				if len(child["category_id"]) == 0 {
					child["category_id"] = json.RawMessage(`null`)
				}
				if len(child["group"]) == 0 {
					child["group"] = json.RawMessage(`null`)
				}
				if len(child["tags"]) == 0 {
					child["tags"] = json.RawMessage(`[]`)
				}
				id := "image-" + uuid.NewString()
				setNode(child, "id", id)
				setNode(child, "kind", "image")
				setNode(child, "title", fmt.Sprintf("%s %d", title, i+1))
				setNode(child, "position", point)
				setNode(child, "generation_task_id", task)
				setNode(child, "generation_batch_id", in.BatchID)
				nodes = append(nodes, child)
				bindings[task] = id
			}
		}
	}
	out := current
	var err error
	out.Nodes, err = json.Marshal(nodes)
	if err != nil {
		return Canvas{}, nil, err
	}
	out.Revision++
	return out, bindings, nil
}
