package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"slices"
)

type canvasHistoryQuery interface {
	query
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// HistoryCanvasAssets reads one account-owned project snapshot. Outputs for
// surviving nodes, active composition sources and every active paid request
// keep their actual historical input IDs, independently of the latest canvas.
func (s *Projects) HistoryCanvasAssets(ctx context.Context, owner, id string, nodeIDs []string, omitOutput string) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := canvasHistoryAssets(ctx, tx, owner, id, nodeIDs, omitOutput)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
func canvasHistoryAssets(ctx context.Context, q canvasHistoryQuery, owner, id string, nodeIDs []string, omitOutput string) ([]string, error) {
	if _, err := load(ctx, q, owner, id); err != nil {
		return nil, err
	}
	nodes := map[string]bool{}
	for _, node := range nodeIDs {
		nodes[node] = true
	}
	if len(nodes) > 10000 {
		return nil, fault.New(422, "invalid_canvas", "历史查询节点过多")
	}
	ordered := make([]string, 0, len(nodes))
	for node := range nodes {
		ordered = append(ordered, node)
	}
	slices.Sort(ordered)
	ids := map[string]bool{}
	add := func(values []string) {
		for _, value := range values {
			ids[value] = true
		}
	}
	if len(ordered) > 0 {
		params := []any{id}
		marks := make([]string, 0, len(ordered))
		for _, node := range ordered {
			params = append(params, node)
			marks = append(marks, "?")
		}
		statement := `SELECT asset_id,inspection_asset_id,input_snapshot,input_revision FROM visual_node_outputs WHERE project_id=? AND node_id IN (` + strings.Join(marks, ",") + ")"
		if omitOutput != "" {
			statement += " AND id!=?"
			params = append(params, omitOutput)
		}
		rows, err := q.QueryContext(ctx, statement, params...)
		if err != nil {
			return nil, err
		}
		err = func() error {
			defer rows.Close()
			for rows.Next() {
				var asset, inspection, snapshot, revision sql.NullString
				if err := rows.Scan(&asset, &inspection, &snapshot, &revision); err != nil {
					return err
				}
				for _, value := range []sql.NullString{asset, inspection} {
					if value.Valid && value.String != "" {
						ids[value.String] = true
					}
				}
				values, err := project.SnapshotCanvasAssets(json.RawMessage(snapshot.String))
				if err != nil {
					return err
				}
				add(values)
				values, err = project.InputRevisionAssets(json.RawMessage(revision.String))
				if err != nil {
					return err
				}
				add(values)
			}
			return rows.Err()
		}()
		if err != nil {
			return nil, err
		}
	}
	batches, err := q.QueryContext(ctx, `SELECT source_items FROM visual_generation_batches WHERE project_id=? AND owner_user_id=? AND batch_kind='composition' AND status IN ('queued','processing')`, id, owner)
	if err != nil {
		return nil, err
	}
	err = func() error {
		defer batches.Close()
		for batches.Next() {
			var raw sql.NullString
			if err := batches.Scan(&raw); err != nil {
				return err
			}
			values, err := project.SnapshotCanvasAssets(json.RawMessage(raw.String))
			if err != nil {
				return err
			}
			add(values)
		}
		return batches.Err()
	}()
	if err != nil {
		return nil, err
	}
	tasks, err := q.QueryContext(ctx, `SELECT request_payload,input_revision FROM visual_generation_tasks WHERE project_id=? AND owner_user_id=? AND status IN ('queued','submitting','pending','processing')`, id, owner)
	if err != nil {
		return nil, err
	}
	err = func() error {
		defer tasks.Close()
		for tasks.Next() {
			var payload, revision sql.NullString
			if err := tasks.Scan(&payload, &revision); err != nil {
				return err
			}
			values, err := project.RequestCanvasAssets(json.RawMessage(payload.String))
			if err != nil {
				return err
			}
			add(values)
			values, err = project.InputRevisionAssets(json.RawMessage(revision.String))
			if err != nil {
				return err
			}
			add(values)
		}
		return tasks.Err()
	}()
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(ids))
	for value := range ids {
		result = append(result, value)
	}
	slices.Sort(result)
	return result, nil
}
