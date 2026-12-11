package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// GenerationSnapshot keeps editor provenance separate from the resolved model
// payload. Both are read in the same owner-scoped SQL snapshot. This read grants
// neither a canvas reservation nor permission to issue a Core model request.
type GenerationSnapshot = generation.Snapshot

func (s *Projects) PrepareGenerationSnapshot(ctx context.Context, owner, id string, raw json.RawMessage, rules generationinput.ReferenceRules) (out GenerationSnapshot, resultErr error) {
	request, err := generationinput.Normalize(raw)
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = prepareGenerationSnapshot(ctx, tx, owner, id, request, rules)
	if err != nil {
		return GenerationSnapshot{}, err
	}
	if err = tx.Rollback(); err != nil {
		return GenerationSnapshot{}, err
	}
	return out, ctx.Err()
}

func prepareGenerationSnapshot(ctx context.Context, q canvasHistoryQuery, owner, id string, request generationinput.Request, rules generationinput.ReferenceRules) (out GenerationSnapshot, err error) {
	out.OwnerID = owner
	out.ProjectID = id
	out.Resolved, err = resolveGenerationInput(ctx, q, owner, id, request, rules)
	if err != nil {
		return out, err
	}
	current, err := loadCanvas(ctx, q, owner, id)
	if err != nil {
		return out, err
	}
	var arguments map[string]json.RawMessage
	if err = json.Unmarshal(request.Arguments, &arguments); err != nil {
		return out, err
	}
	var nodes, edges []entityedit.Item
	if json.Unmarshal(current.Nodes, &nodes) != nil || json.Unmarshal(current.Edges, &edges) != nil {
		return out, fault.New(503, "invalid_canvas", "原画布结构无法核验")
	}
	target := generationText(arguments["canvas_node_id"])
	node := entityedit.Item{"id": json.RawMessage(`"unbound"`), "kind": arguments["kind"]}
	if target != "" {
		found := false
		for _, row := range nodes {
			if entityedit.ID(row) == target {
				node = row
				found = true
				break
			}
		}
		if !found {
			return out, fault.New(404, "canvas_node_not_found", "画布节点不存在")
		}
	}
	inputRaw, err := json.Marshal(out.Resolved.Inputs)
	if err != nil {
		return out, err
	}
	var inputs []entityedit.Item
	if err = json.Unmarshal(inputRaw, &inputs); err != nil {
		return out, err
	}
	out.InputRevision, err = project.FreezeGenerationInput(node, edges, inputs, request.Arguments)
	if err != nil {
		return out, err
	}
	var revision map[string]json.RawMessage
	if err = json.Unmarshal(out.InputRevision, &revision); err != nil {
		return out, err
	}
	var resolved map[string]json.RawMessage
	if err = json.Unmarshal(out.Resolved.Request.Arguments, &resolved); err != nil {
		return out, err
	}
	revision["submitted_prompt"] = resolved["prompt"]
	out.InputRevision, err = json.Marshal(revision)
	return out, err
}
