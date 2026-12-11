package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// Read only Visual-owned rows. The final writer must call this through its
// already-held SQL transaction; no Core request runs under that transaction.
func canvasDependencies(ctx context.Context, q canvasHistoryQuery, owner string, current, candidate project.Canvas) (project.CanvasDependencies, error) {
	result := project.CanvasDependencies{Tasks: map[string]project.CanvasTask{}, Cards: map[string]project.CanvasCard{}, Outputs: []project.CanvasOutput{}}
	if _, err := load(ctx, q, owner, candidate.ProjectID); err != nil {
		return result, err
	}
	var nodes []entityedit.Item
	if err := json.Unmarshal(candidate.Nodes, &nodes); err != nil {
		return result, err
	}
	for _, node := range nodes {
		var id string
		_ = json.Unmarshal(node["generation_task_id"], &id)
		if id == "" {
			continue
		}
		if _, exists := result.Tasks[id]; exists {
			continue
		}
		var task project.CanvasTask
		err := q.QueryRowContext(ctx, `SELECT project_id,generation_kind FROM visual_generation_tasks WHERE id=?`, id).Scan(&task.ProjectID, &task.Kind)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return result, err
		}
		result.Tasks[id] = task
	}
	outputs, err := q.QueryContext(ctx, `SELECT id,project_id,node_id,input_revision,input_snapshot FROM visual_node_outputs WHERE project_id=?`, candidate.ProjectID)
	if err != nil {
		return result, err
	}
	err = func() error {
		defer outputs.Close()
		for outputs.Next() {
			var out project.CanvasOutput
			var revision, snapshot sql.NullString
			if err := outputs.Scan(&out.ID, &out.ProjectID, &out.NodeID, &revision, &snapshot); err != nil {
				return err
			}
			out.InputRevision = json.RawMessage(revision.String)
			out.InputSnapshot = json.RawMessage(snapshot.String)
			result.Outputs = append(result.Outputs, out)
		}
		return outputs.Err()
	}()
	if err != nil {
		return result, err
	}
	// Cards are private to the current account; a matching ID in another account
	// is never a usable fact, even when a caller guesses the original UUID.
	ids, err := project.CanvasCardIDs(candidate)
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		var raw string
		var card project.CanvasCard
		err := q.QueryRowContext(ctx, `SELECT revision,data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&card.Revision, &raw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return result, err
		}
		card.Data = json.RawMessage(raw)
		result.Cards[id] = card
	}
	return result, nil
}
