package storage

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"slices"
	"strings"
	"time"
)

func text(value any) string { out, _ := value.(string); return out }

func (s *Projects) Generation(ctx context.Context, owner, id string, batches bool) (json.RawMessage, error) {
	table, model := "visual_generation_tasks", "GenerationTaskOut"
	if batches {
		table, model = "visual_generation_batches", "GenerationBatchOut"
	}
	rows, err := s.rowsJSON(ctx, "SELECT t.* FROM "+table+" t JOIN visual_workshop_projects p ON p.id=t.project_id WHERE t.id=? AND t.owner_user_id=? AND p.owner_user_id=?", map[string]bool{"request_payload": true, "execution_info": true, "child_task_ids": true}, id, owner, owner)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, fault.New(404, "not_found", "生成任务或批次不存在")
	}
	return contracts.Read(model, generationProjection(rows[0], batches))
}
func recoverable(row map[string]any) bool {
	if row["status"] != "failed" {
		return false
	}
	if text(row["result_url"]) != "" {
		return true
	}
	if text(row["provider_task_id"]) == "" {
		return false
	}
	message := text(row["error_message"])
	if strings.HasPrefix(message, "供应商状态查询暂时失败") {
		return true
	}
	for _, name := range []string{"ConnectError", "ConnectTimeout", "ReadError", "ReadTimeout", "WriteError", "WriteTimeout", "PoolTimeout", "RemoteProtocolError", "ProxyError"} {
		if message == "任务处理失败（"+name+"）" {
			return true
		}
	}
	return false
}
func generationProjection(row map[string]any, batches bool) map[string]any {
	keys := []string{"id", "project_id", "provider_id", "model_id", "provider_kind", "provider_name", "model_slug", "request_payload", "canvas_node_id", "provider_task_id", "status", "progress", "execution_info", "error_message", "result_asset_id", "revision", "created_at", "updated_at", "completed_at"}
	if batches {
		keys = []string{"id", "project_id", "batch_kind", "grid_size", "grid_output", "child_task_ids", "status", "completed_count", "failed_count", "cancelled_count", "result_asset_id", "error_message", "generation_node_id", "revision", "created_at", "updated_at", "completed_at"}
	}
	out := map[string]any{}
	for _, key := range keys {
		value := row[key]
		if strings.HasSuffix(key, "_at") && value != nil {
			switch at := value.(type) {
			case time.Time:
				value = timestamp(at.Format(time.RFC3339Nano))
			case string:
				value = timestamp(at)
			}
		}
		out[key] = value
	}
	if !batches {
		out["kind"] = row["generation_kind"]
		out["can_cancel"] = row["status"] == "queued" && slices.Contains([]string{"image", "video"}, text(row["generation_kind"]))
		out["queue_message"] = nil
		if out["can_cancel"] == true {
			out["queue_message"] = "任务已排队，获得生成额度后将自动执行"
		}
		out["can_retry_materialization"] = recoverable(row)
		if out["request_payload"] == nil {
			out["request_payload"] = map[string]any{}
		}
	}
	if batches && out["child_task_ids"] == nil {
		out["child_task_ids"] = []any{}
	}
	return out
}
func (s *Projects) Generations(ctx context.Context, owner string, input project.GenerationQuery, batches bool) (json.RawMessage, error) {
	if batches {
		input.Node, input.Kind, input.Status = "", "", ""
	}
	if input.Page < 1 || input.PageSize < 1 || input.PageSize > 100 || len(input.Node) > 64 {
		return nil, fault.New(422, "validation_error", "任务分页或节点范围无效")
	}
	if input.Kind != "" && !slices.Contains([]string{"image", "video", "audio"}, input.Kind) || input.Status != "" && !slices.Contains([]string{"queued", "submitting", "pending", "processing", "completed", "failed", "cancelled"}, input.Status) {
		return nil, fault.New(422, "validation_error", "任务类型或状态无效")
	}
	table, nodeField, model := "visual_generation_tasks", "canvas_node_id", "GenerationTaskListOut"
	if batches {
		table, nodeField, model = "visual_generation_batches", "generation_node_id", "GenerationBatchListOut"
	}
	where := "t.owner_user_id=? AND p.owner_user_id=?"
	args := []any{owner, owner}
	if input.Project != "" {
		where += " AND t.project_id=?"
		args = append(args, input.Project)
	}
	if input.CurrentNodes {
		if input.Project == "" {
			return nil, fault.New(422, "validation_error", "节点状态查询必须指定项目")
		}
		if _, err := s.Get(ctx, owner, input.Project); err != nil {
			return nil, err
		}
		identity, active := "generation_task_id", "'queued','submitting','pending','processing'"
		if batches {
			identity, active = "generation_batch_id", "'queued','processing'"
		}
		where += " AND (t.id IN (SELECT json_extract(value,'$." + identity + "') FROM visual_canvas_documents c,json_each(c.nodes) WHERE c.project_id=t.project_id) OR (t." + nodeField + " IN (SELECT json_extract(value,'$.id') FROM visual_canvas_documents c,json_each(c.nodes) WHERE c.project_id=t.project_id) AND t.status IN (" + active + ")))"
	}
	if input.Node != "" {
		where += " AND t." + nodeField + "=?"
		args = append(args, input.Node)
	}
	if input.Kind != "" && !batches {
		where += " AND t.generation_kind=?"
		args = append(args, input.Kind)
	}
	if input.Status != "" {
		where += " AND t.status=?"
		args = append(args, input.Status)
	}
	from := " FROM " + table + " t JOIN visual_workshop_projects p ON p.id=t.project_id WHERE " + where
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.rowsJSON(ctx, "SELECT t.*"+from+" ORDER BY t.created_at DESC,t.id LIMIT ? OFFSET ?", map[string]bool{"request_payload": true, "execution_info": true, "child_task_ids": true}, append(args, input.PageSize, (input.Page-1)*input.PageSize)...)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, row := range rows {
		items = append(items, generationProjection(row, batches))
	}
	return contracts.Read(model, map[string]any{"items": items, "total": total})
}
