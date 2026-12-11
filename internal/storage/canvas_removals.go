package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func canvasDeleteCounted(ctx context.Context, tx *sql.Tx, table, where string, args ...any) error {
	// Table/where are private constants below; caller input is always a value.
	var count int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE "+where, args...).Scan(&count); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+where, args...)
	if err != nil {
		return err
	}
	actual, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if actual != count {
		return fault.New(503, "canvas_write_unconfirmed", "已移除节点的历史清理未确认")
	}
	return nil
}
func removeCanvasNodes(ctx context.Context, tx *sql.Tx, owner string, current, candidate project.Canvas) error {
	var old, nodes []entityedit.Item
	if err := json.Unmarshal(current.Nodes, &old); err != nil {
		return err
	}
	if err := json.Unmarshal(candidate.Nodes, &nodes); err != nil {
		return err
	}
	present := map[string]bool{}
	for _, node := range nodes {
		present[entityedit.ID(node)] = true
	}
	for _, node := range old {
		id := entityedit.ID(node)
		if present[id] {
			continue
		}
		if err := canvasDeleteCounted(ctx, tx, "visual_node_acceptance_bindings", `owner_user_id=? AND project_id=? AND node_id=?`, owner, current.ProjectID, id); err != nil {
			return err
		}
		// Accepted review runs keep the exact output evidence even after the live
		// node is removed. This is the original provider's retention exception.
		if err := canvasDeleteCounted(ctx, tx, "visual_node_outputs", `project_id=? AND node_id=? AND id NOT IN (SELECT output_id FROM visual_acceptance_runs WHERE project_id=?)`, current.ProjectID, id, current.ProjectID); err != nil {
			return err
		}
	}
	return nil
}
