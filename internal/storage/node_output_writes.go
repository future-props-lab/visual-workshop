package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

// NodeOutputWrites edits one node's version history under the owning canvas CAS.
type NodeOutputWrites struct{ Projects *Projects }

type NodeOutputCreateInput struct {
	Expected *int64  `json:"expected_revision"`
	AssetID  *string `json:"asset_id"`
	Text     *string `json:"text"`
}

type NodeFinalOutputInput struct {
	Expected *int64 `json:"expected_revision"`
	OutputID string `json:"output_id"`
}

type NodeOutputBindingInput struct {
	Expected *int64 `json:"expected_revision"`
	TaskID   string `json:"generation_task_id"`
}

var activeTaskStatuses = []string{"queued", "submitting", "pending", "processing"}

func (w NodeOutputWrites) revision(value *int64) (int64, error) {
	if value == nil || *value < 0 {
		return 0, fault.New(422, "validation_error", "需要画布修订号")
	}
	return *value, nil
}

func findCanvasNode(nodes []entityedit.Item, id string) (entityedit.Item, bool) {
	for _, node := range nodes {
		if entityedit.ID(node) == id {
			return node, true
		}
	}
	return nil, false
}

// mutate reads the owner's canvas in the write transaction, lets apply change
// the node document, then claims exactly the expected revision.
func (w NodeOutputWrites) mutate(ctx context.Context, owner, projectID string, expected int64, apply func(context.Context, *sql.Tx, project.Canvas, []entityedit.Item) error) (project.Canvas, error) {
	if w.Projects == nil {
		return project.Canvas{}, fault.New(503, "canvas_unavailable", "画布写入尚未连接")
	}
	var result project.Canvas
	var current project.Canvas
	conflict := false
	err := sqlite.Transaction(ctx, w.Projects.db, func(tx *sql.Tx) error {
		var err error
		current, err = loadCanvas(ctx, tx, owner, projectID)
		if err != nil {
			var problem *fault.Error
			if errors.As(err, &problem) && problem.Status == 404 {
				return fault.New(404, "not_found", "节点不存在")
			}
			return err
		}
		if current.Revision != expected {
			conflict = true
			return nil
		}
		var nodes []entityedit.Item
		if err = json.Unmarshal(current.Nodes, &nodes); err != nil {
			return fault.New(409, "canvas_invalid", "原画布节点无效")
		}
		if err = apply(ctx, tx, current, nodes); err != nil {
			return err
		}
		encoded, err := json.Marshal(nodes)
		if err != nil {
			return err
		}
		updated, err := tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=?`, string(encoded), stamp(), projectID, expected)
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			conflict = true
			return nil
		}
		result, err = loadCanvas(ctx, tx, owner, projectID)
		return err
	})
	if err != nil {
		return project.Canvas{}, err
	}
	if conflict {
		raw, _ := json.Marshal(current)
		return project.Canvas{}, &fault.Error{Status: 409, Code: "canvas_revision_conflict", Detail: "画布已变化，请刷新后重试", Current: raw, ExpectedRevision: &expected, CurrentRevision: &current.Revision}
	}
	return result, nil
}

func outputVersion(ctx context.Context, tx *sql.Tx, projectID, nodeID string, node entityedit.Item) (int64, int64, error) {
	var maximum, finals int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0),COALESCE(SUM(CASE WHEN is_final=1 THEN 1 ELSE 0 END),0) FROM visual_node_outputs WHERE project_id=? AND node_id=?`, projectID, nodeID).Scan(&maximum, &finals); err != nil {
		return 0, 0, err
	}
	var sequence int64
	raw := node["output_sequence"]
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &sequence); err != nil {
			return 0, 0, fault.New(409, "output_state_conflict", "输出版本序号无效")
		}
	}
	if sequence > maximum {
		maximum = sequence
	}
	if maximum < 0 || maximum == math.MaxInt64 {
		return 0, 0, fault.New(409, "output_state_conflict", "输出版本无效或已超限")
	}
	return maximum + 1, finals, nil
}

func clearFinalOutputs(ctx context.Context, tx *sql.Tx, projectID, nodeID string, finals int64) error {
	r, err := tx.ExecContext(ctx, `UPDATE visual_node_outputs SET is_final=0 WHERE project_id=? AND node_id=? AND is_final=1`, projectID, nodeID)
	if err != nil {
		return err
	}
	affected, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if affected != finals {
		return fault.New(503, "canvas_write_unconfirmed", "旧最终输出状态未确认")
	}
	return nil
}

func (w NodeOutputWrites) AppendOutput(ctx context.Context, owner, projectID, nodeID string, in NodeOutputCreateInput) (project.Canvas, error) {
	expected, err := w.revision(in.Expected)
	if err != nil {
		return project.Canvas{}, err
	}
	if in.Text != nil && len([]rune(*in.Text)) > 20000 {
		return project.Canvas{}, fault.New(422, "validation_error", "输出正文过长")
	}
	return w.mutate(ctx, owner, projectID, expected, func(ctx context.Context, tx *sql.Tx, current project.Canvas, nodes []entityedit.Item) error {
		node, ok := findCanvasNode(nodes, nodeID)
		if !ok {
			return fault.New(404, "not_found", "节点不存在")
		}
		kind := canvasItemString(node, "kind")
		version, finals, err := outputVersion(ctx, tx, projectID, nodeID, node)
		if err != nil {
			return err
		}
		if err = clearFinalOutputs(ctx, tx, projectID, nodeID, finals); err != nil {
			return err
		}
		var asset, text sql.NullString
		source := "uploaded"
		inputRevision := json.RawMessage(`null`)
		if kind == "text" {
			source = "text"
			if in.Text != nil {
				text = sql.NullString{String: *in.Text, Valid: true}
			}
		} else {
			if in.AssetID != nil {
				asset = sql.NullString{String: *in.AssetID, Valid: *in.AssetID != ""}
			}
			var edges []entityedit.Item
			if err = json.Unmarshal(current.Edges, &edges); err != nil {
				return fault.New(409, "canvas_invalid", "原画布连线无效")
			}
			resolved, err := resolveUploadInputs(ctx, tx, projectID, nodeID, edges)
			if err != nil {
				return err
			}
			frozen, err := project.FreezeCanvasOutputInput(node, edges, resolved)
			if err != nil {
				return err
			}
			inputRevision = frozen
		}
		id := uuid.NewString()
		if err = canvasWriteOne(ctx, tx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,text,source,source_key,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,?,?,?,?,?,?,?,'[]',?,1,?)`,
			id, projectID, nodeID, version, kind, nullableString(asset), nullableString(text), source, uuid.NewString(), string(inputRevision), stamp()); err != nil {
			return err
		}
		canvasSet(node, "output_sequence", version)
		canvasSet(node, "approved", false)
		canvasSet(node, "final_output_id", id)
		canvasSet(node, "final_version", version)
		if kind == "text" {
			if text.Valid {
				canvasSet(node, "text", text.String)
			} else {
				canvasSet(node, "text", nil)
			}
		} else if asset.Valid {
			canvasSet(node, "asset_id", asset.String)
		} else {
			canvasSet(node, "asset_id", nil)
		}
		return nil
	})
}

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func (w NodeOutputWrites) SetFinalOutput(ctx context.Context, owner, projectID, nodeID string, in NodeFinalOutputInput) (project.Canvas, error) {
	expected, err := w.revision(in.Expected)
	if err != nil {
		return project.Canvas{}, err
	}
	if in.OutputID == "" {
		return project.Canvas{}, fault.New(422, "validation_error", "需要输出版本")
	}
	return w.mutate(ctx, owner, projectID, expected, func(ctx context.Context, tx *sql.Tx, current project.Canvas, nodes []entityedit.Item) error {
		node, ok := findCanvasNode(nodes, nodeID)
		if !ok {
			return fault.New(404, "not_found", "节点不存在")
		}
		var version int64
		var asset, text sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT version,asset_id,text FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, in.OutputID).Scan(&version, &asset, &text); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "输出版本不存在")
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE visual_node_outputs SET is_final=0 WHERE project_id=? AND node_id=?`, projectID, nodeID); err != nil {
			return err
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_node_outputs SET is_final=1 WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, in.OutputID); err != nil {
			return err
		}
		kind := canvasItemString(node, "kind")
		if canvasItemString(node, "final_output_id") != in.OutputID {
			canvasSet(node, "approved", false)
		}
		sequence := int64(0)
		if raw := node["output_sequence"]; len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &sequence)
		}
		if version > sequence {
			sequence = version
		}
		canvasSet(node, "final_output_id", in.OutputID)
		canvasSet(node, "final_version", version)
		canvasSet(node, "output_sequence", sequence)
		if kind == "text" {
			textValue := ""
			if text.Valid {
				textValue = text.String
			}
			canvasSet(node, "text", textValue)
		} else if asset.Valid {
			canvasSet(node, "asset_id", asset.String)
		} else {
			canvasSet(node, "asset_id", nil)
		}
		return nil
	})
}

func (w NodeOutputWrites) DeleteOutput(ctx context.Context, owner, projectID, nodeID, outputID string, expected int64) (project.Canvas, error) {
	if _, err := w.revision(&expected); err != nil {
		return project.Canvas{}, err
	}
	return w.mutate(ctx, owner, projectID, expected, func(ctx context.Context, tx *sql.Tx, current project.Canvas, nodes []entityedit.Item) error {
		node, ok := findCanvasNode(nodes, nodeID)
		if !ok {
			return fault.New(404, "not_found", "节点不存在")
		}
		var source string
		if err := tx.QueryRowContext(ctx, `SELECT source FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, outputID).Scan(&source); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "输出版本不存在")
			}
			return err
		}
		if err := outputInUse(ctx, tx, projectID, current, outputID); err != nil {
			return err
		}
		isFinal := canvasItemString(node, "final_output_id") == outputID
		if isFinal && source != "uploaded" {
			return fault.New(409, "output_in_use", "请先切换最终输出，再删除版本")
		}
		var replacementVersion int64
		var replacementAsset, replacementID sql.NullString
		hasReplacement := false
		if isFinal {
			err := tx.QueryRowContext(ctx, `SELECT id,version,asset_id FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id!=? ORDER BY version DESC,id LIMIT 1`, projectID, nodeID, outputID).Scan(&replacementID, &replacementVersion, &replacementAsset)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			hasReplacement = err == nil
		}
		if isFinal {
			canvasSet(node, "approved", false)
			if hasReplacement {
				canvasSet(node, "final_output_id", replacementID.String)
				canvasSet(node, "final_version", replacementVersion)
				if replacementAsset.Valid {
					canvasSet(node, "asset_id", replacementAsset.String)
				} else {
					canvasSet(node, "asset_id", nil)
				}
				if err := canvasWriteOne(ctx, tx, `UPDATE visual_node_outputs SET is_final=1 WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, replacementID.String); err != nil {
					return err
				}
			} else {
				canvasSet(node, "final_output_id", nil)
				canvasSet(node, "final_version", nil)
				canvasSet(node, "asset_id", nil)
			}
		}
		return canvasWriteOne(ctx, tx, `DELETE FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, outputID)
	})
}

// outputInUse refuses to delete any version another canvas fact still fixes.
func outputInUse(ctx context.Context, tx *sql.Tx, projectID string, current project.Canvas, outputID string) error {
	var edges []entityedit.Item
	if err := json.Unmarshal(current.Edges, &edges); err != nil {
		return fault.New(409, "canvas_invalid", "原画布连线无效")
	}
	for _, edge := range edges {
		if canvasItemString(edge, "output_id") == outputID {
			return fault.New(409, "output_in_use", "请先解除固定引用，再删除版本")
		}
	}
	var nodes []entityedit.Item
	if err := json.Unmarshal(current.Nodes, &nodes); err != nil {
		return fault.New(409, "canvas_invalid", "原画布节点无效")
	}
	for _, node := range nodes {
		var draft map[string]json.RawMessage
		if json.Unmarshal(node["generation_draft"], &draft) != nil || draft == nil {
			continue
		}
		for _, refs := range referenceVersions(draft) {
			var incoming []entityedit.Item
			if json.Unmarshal(refs["incoming_edges"], &incoming) != nil {
				continue
			}
			for _, edge := range incoming {
				if canvasItemString(edge, "output_id") == outputID {
					return fault.New(409, "output_in_use", "请先解除各输入版本的固定引用，再删除版本")
				}
			}
		}
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(activeTaskStatuses)), ",")
	args := []any{projectID}
	for _, status := range activeTaskStatuses {
		args = append(args, status)
	}
	rows, err := tx.QueryContext(ctx, `SELECT input_revision FROM visual_generation_tasks WHERE project_id=? AND status IN (`+marks+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw sql.NullString
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if resolvedInputsReference(raw, outputID) {
			return fault.New(409, "output_in_use", "版本被正在执行的任务引用，不能删除")
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	histories, err := tx.QueryContext(ctx, `SELECT input_snapshot,input_revision FROM visual_node_outputs WHERE project_id=? AND id!=?`, projectID, outputID)
	if err != nil {
		return err
	}
	defer histories.Close()
	for histories.Next() {
		var snapshot, revision sql.NullString
		if err := histories.Scan(&snapshot, &revision); err != nil {
			return err
		}
		if outputJSONReferences(snapshot.String, outputID) || revisionReferences(revision, outputID) {
			return fault.New(409, "output_in_use", "版本被历史输出的输入引用，不能删除")
		}
	}
	if err := histories.Err(); err != nil {
		return err
	}
	var runs int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_acceptance_runs WHERE project_id=? AND output_id=?`, projectID, outputID).Scan(&runs); err != nil {
		return err
	}
	if runs > 0 {
		return fault.New(409, "output_in_use", "版本被验收记录引用，不能删除")
	}
	return nil
}

func referenceVersions(draft map[string]json.RawMessage) []map[string]json.RawMessage {
	out := []map[string]json.RawMessage{draft}
	var versions []map[string]json.RawMessage
	if json.Unmarshal(draft["prompt_versions"], &versions) == nil {
		for _, version := range versions {
			var refs map[string]json.RawMessage
			if json.Unmarshal(version["references"], &refs) == nil && refs != nil {
				out = append(out, refs)
			}
		}
	}
	return out
}

func outputJSONReferences(raw, outputID string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	var items []map[string]any
	if json.Unmarshal([]byte(raw), &items) != nil {
		return false
	}
	for _, item := range items {
		if item["output_id"] == outputID {
			return true
		}
	}
	return false
}

func resolvedInputsReference(raw sql.NullString, outputID string) bool {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" || raw.String == "null" {
		return false
	}
	var value map[string]json.RawMessage
	if json.Unmarshal([]byte(raw.String), &value) != nil {
		return false
	}
	var items []map[string]any
	if json.Unmarshal(value["resolved_inputs"], &items) != nil {
		return false
	}
	for _, item := range items {
		if item["output_id"] == outputID {
			return true
		}
	}
	return false
}

func revisionReferences(raw sql.NullString, outputID string) bool {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" || raw.String == "null" {
		return false
	}
	var value map[string]json.RawMessage
	if json.Unmarshal([]byte(raw.String), &value) != nil {
		return false
	}
	for _, key := range []string{"resolved_inputs", "references"} {
		var items []map[string]any
		if json.Unmarshal(value[key], &items) != nil {
			var refs map[string]json.RawMessage
			if json.Unmarshal(value[key], &refs) != nil {
				continue
			}
			var incoming []map[string]any
			if json.Unmarshal(refs["incoming_edges"], &incoming) != nil {
				continue
			}
			items = incoming
		}
		for _, item := range items {
			if item["output_id"] == outputID {
				return true
			}
		}
	}
	return false
}

func (w NodeOutputWrites) BindOutput(ctx context.Context, owner, projectID, nodeID, outputID string, in NodeOutputBindingInput) (project.Canvas, error) {
	expected, err := w.revision(in.Expected)
	if err != nil {
		return project.Canvas{}, err
	}
	if in.TaskID == "" || len(in.TaskID) > 64 {
		return project.Canvas{}, fault.New(422, "validation_error", "需要生成任务编号")
	}
	return w.mutate(ctx, owner, projectID, expected, func(ctx context.Context, tx *sql.Tx, current project.Canvas, nodes []entityedit.Item) error {
		node, ok := findCanvasNode(nodes, nodeID)
		if !ok {
			return fault.New(404, "not_found", "节点不存在")
		}
		var asset, revision sql.NullString
		var source, bound sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT asset_id,source,generation_task_id,input_revision FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, outputID).Scan(&asset, &source, &bound, &revision); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "输出版本不存在")
			}
			return err
		}
		var taskRevision, payload, kind, canvasNode sql.NullString
		taskCondition := "canvas_node_id=?"
		taskArgs := []any{in.TaskID, owner, projectID, canvasItemString(node, "kind"), nodeID}
		if asset.Valid && asset.String != "" {
			taskCondition = `(canvas_node_id=? OR EXISTS (SELECT 1 FROM visual_node_outputs o WHERE o.project_id=visual_generation_tasks.project_id AND o.node_id=visual_generation_tasks.canvas_node_id AND o.generation_task_id=visual_generation_tasks.id AND o.kind=? AND o.source='generated' AND o.asset_id=?))`
			taskArgs = append(taskArgs, canvasItemString(node, "kind"), asset.String)
		}
		if err := tx.QueryRowContext(ctx, `SELECT input_revision,request_payload,generation_kind,canvas_node_id FROM visual_generation_tasks WHERE id=? AND owner_user_id=? AND project_id=? AND generation_kind=? AND `+taskCondition, taskArgs...).Scan(&taskRevision, &payload, &kind, &canvasNode); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "原任务不属于当前镜头或不可用")
			}
			return err
		}
		if source.String != "uploaded" && source.String != "legacy" && bound.String != in.TaskID {
			return fault.New(409, "input_binding_mismatch", "生成输出只能关联其原任务")
		}
		storedStatus := revisionStatus(json.RawMessage(revision.String), revision.Valid)
		if (storedStatus == "complete" || storedStatus == "recovered") && bound.String != in.TaskID {
			return fault.New(409, "input_already_bound", "输出已有输入绑定，不能改写历史")
		}
		var sourceNode entityedit.Item
		if canvasNode.Valid {
			sourceNode, _ = findCanvasNode(nodes, canvasNode.String)
		}
		raw, recoveredStatus, err := legacyOutputInput(in.TaskID, canvasNode, kind.String, payload, taskRevision, sourceNode)
		if err != nil {
			return err
		}
		if len(raw) == 0 || (recoveredStatus != "complete" && recoveredStatus != "recovered") {
			return fault.New(422, "input_history_incomplete", "原任务的输入记录不足，无法恢复")
		}
		boundRaw, err := project.BindGenerationOutputInput(raw, nodeID)
		if err != nil {
			return err
		}
		if storedStatus == "" || storedStatus == "partial" {
			if err := canvasWriteOne(ctx, tx, `UPDATE visual_node_outputs SET input_revision=?,generation_task_id=? WHERE project_id=? AND node_id=? AND id=?`, string(boundRaw), in.TaskID, projectID, nodeID, outputID); err != nil {
				return err
			}
		}
		return nil
	})
}

func revisionStatus(raw json.RawMessage, valid bool) string {
	if !valid || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	if value.Status == "" {
		return "complete"
	}
	return value.Status
}

// legacyOutputInput returns the task's frozen editor input or a labelled
// recovery of the submitted request. Incomplete requests stay partial.
func legacyOutputInput(taskID string, canvasNode sql.NullString, kind string, payload, stored sql.NullString, node entityedit.Item) (json.RawMessage, string, error) {
	if stored.Valid && strings.TrimSpace(stored.String) != "" && stored.String != "null" {
		raw := json.RawMessage(stored.String)
		return raw, revisionStatus(raw, true), nil
	}
	if !payload.Valid {
		return nil, "", nil
	}
	nodeID := canvasNode.String
	if nodeID == "" {
		nodeID = taskID
	}
	raw := project.RecoverOutputInput(taskID, nodeID, kind, json.RawMessage(payload.String), json.RawMessage(stored.String), node)
	if len(raw) == 0 {
		return nil, "", nil
	}
	return raw, revisionStatus(raw, true), nil
}

// InputCandidates lists recoverable generation tasks for one output.
func (w NodeOutputWrites) InputCandidates(ctx context.Context, owner, projectID, nodeID, outputID string) (json.RawMessage, error) {
	canvas, err := w.Projects.Canvas(ctx, owner, projectID)
	if err != nil {
		return nil, err
	}
	var nodes []entityedit.Item
	if err := json.Unmarshal(canvas.Nodes, &nodes); err != nil {
		return nil, fault.New(409, "canvas_invalid", "原画布节点无效")
	}
	node, ok := findCanvasNode(nodes, nodeID)
	if !ok {
		return nil, fault.New(404, "not_found", "节点不存在")
	}
	var asset sql.NullString
	if err := w.Projects.db.QueryRowContext(ctx, `SELECT asset_id FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, projectID, nodeID, outputID).Scan(&asset); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fault.New(404, "not_found", "输出版本不存在")
		}
		return nil, err
	}
	kind := canvasItemString(node, "kind")
	taskCondition := "canvas_node_id=?"
	taskArgs := []any{projectID, owner, kind, nodeID}
	if asset.Valid && asset.String != "" {
		taskCondition = `(canvas_node_id=? OR EXISTS (SELECT 1 FROM visual_node_outputs o WHERE o.project_id=visual_generation_tasks.project_id AND o.node_id=visual_generation_tasks.canvas_node_id AND o.generation_task_id=visual_generation_tasks.id AND o.kind=? AND o.source='generated' AND o.asset_id=?))`
		taskArgs = append(taskArgs, kind, asset.String)
	}
	rows, err := w.Projects.db.QueryContext(ctx, `SELECT id,CAST(created_at AS TEXT),canvas_node_id,request_payload,input_revision FROM visual_generation_tasks WHERE project_id=? AND owner_user_id=? AND generation_kind=? AND `+taskCondition+` ORDER BY created_at DESC LIMIT 100`,
		taskArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, payload, stored, canvasNode sql.NullString
		if err := rows.Scan(&id, &created, &canvasNode, &payload, &stored); err != nil {
			return nil, err
		}
		var sourceNode entityedit.Item
		if canvasNode.Valid {
			sourceNode, _ = findCanvasNode(nodes, canvasNode.String)
		}
		raw, status, err := legacyOutputInput(id.String, canvasNode, kind, payload, stored, sourceNode)
		if err != nil {
			return nil, err
		}
		if len(raw) == 0 || (status != "complete" && status != "recovered") {
			continue
		}
		var revision any
		if decodeDeletion(string(raw), &revision) != nil {
			continue
		}
		items = append(items, map[string]any{"generation_task_id": id.String, "created_at": timestamp(created.String), "input_revision": revision})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"items": items})
}
