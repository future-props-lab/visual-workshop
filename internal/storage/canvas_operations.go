package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type CanvasOperation struct {
	Action   string          `json:"action"`
	ID       string          `json:"id"`
	Entity   string          `json:"entity"`
	ParentID *string         `json:"parent_id"`
	Index    *int            `json:"index"`
	Value    entityedit.Item `json:"value"`
}

type CanvasOperationInput struct {
	RequestID  string            `json:"request_id"`
	Expected   jsonio.Integer64  `json:"expected_revision"`
	Operations []CanvasOperation `json:"operations"`
}

// ApplyCanvasOperations applies one revision-checked edit batch and records its
// receipt in the same transaction as the canvas write.
func (s *Projects) ApplyCanvasOperations(ctx context.Context, owner, projectID string, input CanvasOperationInput, fresh func(context.Context) error) (project.Canvas, error) {
	if input.RequestID == "" || len(input.RequestID) > 64 || input.Expected < 0 || len(input.Operations) < 1 || len(input.Operations) > 1000 {
		return project.Canvas{}, fault.New(422, "validation_error", "画布操作请求无效")
	}
	body, err := json.Marshal(map[string]any{"request_id": input.RequestID, "expected_revision": input.Expected, "operations": input.Operations})
	if err != nil {
		return project.Canvas{}, err
	}
	scope := operations.Scope{Owner: owner, Kind: "visual", Resource: projectID, Request: digest("canvas-operations:" + input.RequestID), Fingerprint: digest(string(body))}
	if saved, found, err := operations.Lookup(ctx, s.db, scope); err != nil {
		return project.Canvas{}, err
	} else if found {
		var value project.Canvas
		if json.Unmarshal(saved, &value) != nil {
			return project.Canvas{}, fault.New(409, "canvas_operation_conflict", "画布操作回执无法读取")
		}
		return value, nil
	}
	if _, err := s.Get(ctx, owner, projectID); err != nil {
		return project.Canvas{}, err
	}
	if err := operations.Reserve(ctx, s.db, scope); err != nil {
		return project.Canvas{}, err
	}
	current, err := s.Canvas(ctx, owner, projectID)
	if err != nil {
		return project.Canvas{}, err
	}
	if current.Revision != int64(input.Expected) {
		return project.Canvas{}, canvasOperationConflict(current)
	}
	nodes, edges, err := transformCanvasOperations(current, input.Operations)
	if err != nil {
		return project.Canvas{}, err
	}
	var categories []project.Category
	var groups []project.CanvasGroup
	if err := json.Unmarshal(current.Categories, &categories); err != nil {
		return project.Canvas{}, fault.New(409, "canvas_invalid", "画布分类无效")
	}
	if err := json.Unmarshal(current.Groups, &groups); err != nil {
		return project.Canvas{}, fault.New(409, "canvas_invalid", "画布分组无效")
	}
	candidate := project.CanvasInput{Expected: jsonio.Integer64(current.Revision), Nodes: nodes, Edges: edges, Categories: categories, Groups: groups, Cards: current.Cards}
	value, err := s.putCanvas(ctx, owner, projectID, candidate, fresh, func(ctx context.Context, tx *sql.Tx, saved project.Canvas, _ string) error {
		return operations.Record(ctx, tx, scope, saved)
	})
	if err != nil {
		var problem *fault.Error
		if errors.As(err, &problem) && problem.Code == "revision_conflict" {
			if latest, loadErr := s.Canvas(ctx, owner, projectID); loadErr == nil {
				return project.Canvas{}, canvasOperationConflict(latest)
			}
		}
		return project.Canvas{}, err
	}
	return value, nil
}

func canvasOperationConflict(current project.Canvas) error {
	raw, _ := json.Marshal(current)
	return &fault.Error{Status: 409, Code: "canvas_revision_conflict", Detail: "画布已变化，请刷新后重试", Current: raw}
}

func transformCanvasOperations(current project.Canvas, operationsList []CanvasOperation) ([]entityedit.Item, []entityedit.Item, error) {
	var nodes, edges []entityedit.Item
	if json.Unmarshal(current.Nodes, &nodes) != nil {
		return nil, nil, fault.New(409, "canvas_invalid", "画布节点无效")
	}
	if len(current.Edges) > 0 && json.Unmarshal(current.Edges, &edges) != nil {
		return nil, nil, fault.New(409, "canvas_invalid", "画布连线无效")
	}
	for _, operation := range operationsList {
		var err error
		if operation.ID == "" {
			return nil, nil, fault.New(422, "invalid_operation", "操作标识无效")
		}
		edit := entityedit.Operation{Action: operation.Action, ID: operation.ID, ParentID: operation.ParentID, Index: operation.Index, Value: operation.Value}
		switch operation.Entity {
		case "node":
			nodes, err = entityedit.Edit(nodes, edit)
			if err != nil {
				return nil, nil, err
			}
			if operation.Action == "duplicate" {
				newID := rawItemString(operation.Value, "id")
				for _, node := range nodes {
					if entityedit.ID(node) == newID {
						node["approved"], _ = json.Marshal(false)
					}
				}
			}
			if operation.Action == "remove" {
				kept := edges[:0]
				for _, edge := range edges {
					if rawItemString(edge, "source_node_id") == operation.ID || rawItemString(edge, "target_node_id") == operation.ID {
						continue
					}
					kept = append(kept, edge)
				}
				edges = kept
			}
		case "edge":
			edges, err = entityedit.Edit(edges, edit)
			if err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, fault.New(422, "invalid_operation", "操作实体无效")
		}
	}
	return nodes, edges, nil
}

func rawItemString(item entityedit.Item, key string) string {
	var value string
	_ = json.Unmarshal(item[key], &value)
	return value
}
