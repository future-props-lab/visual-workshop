package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func canvasItemString(item entityedit.Item, key string) string {
	var value string
	_ = json.Unmarshal(item[key], &value)
	return value
}
func canvasSet(item entityedit.Item, key string, value any) { item[key], _ = json.Marshal(value) }
func canvasWriteOne(ctx context.Context, tx *sql.Tx, statement string, args ...any) error {
	result, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fault.New(503, "canvas_write_unconfirmed", "画布结果写入未确认")
	}
	return nil
}

// resolveUploadInputs observes the exact output rows visible under the caller's
// canvas write transaction. Missing legacy outputs remain explicitly partial.
func resolveUploadInputs(ctx context.Context, tx *sql.Tx, id, node string, edges []entityedit.Item) ([]entityedit.Item, error) {
	inputs := []entityedit.Item{}
	for _, edge := range edges {
		if canvasItemString(edge, "target_node_id") != node {
			continue
		}
		source, outputID := canvasItemString(edge, "source_node_id"), canvasItemString(edge, "output_id")
		if canvasItemString(edge, "binding") != "fixed" {
			rows, err := tx.QueryContext(ctx, `SELECT id FROM visual_node_outputs WHERE project_id=? AND node_id=? AND is_final=1`, id, source)
			if err != nil {
				return nil, err
			}
			found := []string{}
			err = func() error {
				defer rows.Close()
				for rows.Next() {
					var out string
					if err := rows.Scan(&out); err != nil {
						return err
					}
					found = append(found, out)
				}
				return rows.Err()
			}()
			if err != nil {
				return nil, err
			}
			if len(found) > 1 {
				return nil, fault.New(409, "output_state_conflict", "上游存在多个最终输出，需先核对")
			}
			outputID = ""
			if len(found) == 1 {
				outputID = found[0]
			}
		}
		var asset, text sql.NullString
		var version sql.NullInt64
		if outputID != "" {
			var actualProject, actualNode string
			err := tx.QueryRowContext(ctx, `SELECT project_id,node_id,asset_id,text,version FROM visual_node_outputs WHERE id=?`, outputID).Scan(&actualProject, &actualNode, &asset, &text, &version)
			if err != nil {
				return nil, err
			}
			if actualProject != id || actualNode != source {
				return nil, fault.New(422, "invalid_output_reference", "输入版本不属于上游节点")
			}
		}
		item := entityedit.Item{}
		canvasSet(item, "edge_id", entityedit.ID(edge))
		canvasSet(item, "node_id", source)
		for _, key := range []string{"output_id", "asset_id", "text", "version"} {
			item[key] = json.RawMessage(`null`)
		}
		if outputID != "" {
			canvasSet(item, "output_id", outputID)
		}
		if asset.Valid {
			canvasSet(item, "asset_id", asset.String)
		}
		if text.Valid {
			canvasSet(item, "text", text.String)
		}
		if version.Valid {
			canvasSet(item, "version", version.Int64)
		}
		inputs = append(inputs, item)
	}
	return inputs, nil
}

func registerCanvasUploads(ctx context.Context, tx *sql.Tx, current project.Canvas, candidate *project.Canvas) error {
	var old, nodes, edges []entityedit.Item
	if err := json.Unmarshal(current.Nodes, &old); err != nil {
		return err
	}
	if err := json.Unmarshal(candidate.Nodes, &nodes); err != nil {
		return err
	}
	if err := json.Unmarshal(candidate.Edges, &edges); err != nil {
		return err
	}
	previous := map[string]entityedit.Item{}
	for _, node := range old {
		previous[entityedit.ID(node)] = node
	}
	for _, node := range nodes {
		if canvasItemString(node, "kind") == "text" {
			continue
		}
		prior := previous[entityedit.ID(node)]
		asset := canvasItemString(node, "asset_id")
		if asset == "" && canvasItemString(prior, "final_output_id") != "" {
			node["asset_id"] = append(json.RawMessage{}, prior["asset_id"]...)
			continue
		}
		if asset == "" || asset == canvasItemString(prior, "asset_id") {
			continue
		}
		inputs, err := resolveUploadInputs(ctx, tx, candidate.ProjectID, entityedit.ID(node), edges)
		if err != nil {
			return err
		}
		frozen, err := project.FreezeCanvasOutputInput(node, edges, inputs)
		if err != nil {
			return err
		}
		var maximum, finals int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0),COALESCE(SUM(CASE WHEN is_final=1 THEN 1 ELSE 0 END),0) FROM visual_node_outputs WHERE project_id=? AND node_id=?`, candidate.ProjectID, entityedit.ID(node)).Scan(&maximum, &finals); err != nil {
			return err
		}
		var sequence int64
		if raw := node["output_sequence"]; len(raw) > 0 && string(raw) != "null" {
			if err = json.Unmarshal(raw, &sequence); err != nil {
				return err
			}
		}
		if sequence > maximum {
			maximum = sequence
		}
		if maximum < 0 || maximum == int64(^uint64(0)>>1) {
			return fault.New(409, "output_state_conflict", "输出版本无效或已超限")
		}
		updated, err := tx.ExecContext(ctx, `UPDATE visual_node_outputs SET is_final=0 WHERE project_id=? AND node_id=? AND is_final=1`, candidate.ProjectID, entityedit.ID(node))
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected != finals {
			return fault.New(503, "canvas_write_unconfirmed", "旧最终输出状态未确认")
		}
		identity, version := uuid.NewString(), maximum+1
		err = canvasWriteOne(ctx, tx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,?,?,?,?,'uploaded',?,'[]',?,1,?)`, identity, candidate.ProjectID, entityedit.ID(node), version, canvasItemString(node, "kind"), asset, uuid.NewString(), string(frozen), stamp())
		if err != nil {
			return err
		}
		canvasSet(node, "output_sequence", version)
		canvasSet(node, "approved", false)
		canvasSet(node, "final_output_id", identity)
		canvasSet(node, "final_version", version)
	}
	var err error
	candidate.Nodes, err = json.Marshal(nodes)
	return err
}
