package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func (s *Projects) Card(ctx context.Context, owner, projectID, id string) (json.RawMessage, error) {
	if projectID != "" {
		if _, e := s.Get(ctx, owner, projectID); e != nil {
			return nil, e
		}
	}
	rows, e := s.rowsJSON(ctx, `SELECT id,revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, map[string]bool{"data": true, "media_projects": true}, owner, id)
	if e != nil {
		return nil, e
	}
	if len(rows) != 1 {
		return nil, fault.New(404, "not_found", "设定卡不存在")
	}
	return cardRead(rows[0])
}
func (s *Projects) CreationLinks(ctx context.Context, owner, id string) (json.RawMessage, error) {
	if _, e := s.Get(ctx, owner, id); e != nil {
		return nil, e
	}
	rows, e := s.rowsJSON(ctx, `SELECT scenes,objects,revision FROM visual_creation_links WHERE project_id=?`, map[string]bool{"scenes": true, "objects": true}, id)
	if e != nil {
		return nil, e
	}
	out := map[string]any{"scenes": []any{}, "objects": []any{}, "revision": 0}
	if len(rows) == 1 {
		out = rows[0]
	}
	return contracts.Read("CreationLinksOut", out)
}
func (s *Projects) PrevisScenes(ctx context.Context, owner, id string) ([]json.RawMessage, error) {
	if _, e := s.Get(ctx, owner, id); e != nil {
		return nil, e
	}
	rows, e := s.rowsJSON(ctx, `SELECT id,title,revision,CAST(updated_at AS TEXT) AS updated_at FROM visual_previs_scenes WHERE project_id=? ORDER BY created_at,id`, nil, id)
	if e != nil {
		return nil, e
	}
	out := []json.RawMessage{}
	for _, r := range rows {
		r["updated_at"] = timestamp(text(r["updated_at"]))
		v, e := contracts.Read("PrevisSceneSummary", r)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Projects) PrevisScene(ctx context.Context, owner, projectID, id string) (json.RawMessage, error) {
	if _, e := s.Get(ctx, owner, projectID); e != nil {
		return nil, e
	}
	rows, e := s.rowsJSON(ctx, `SELECT id,title,revision,format_version,document,script_source,CAST(updated_at AS TEXT) AS updated_at FROM visual_previs_scenes WHERE project_id=? AND id=?`, map[string]bool{"document": true, "script_source": true}, projectID, id)
	if e != nil {
		return nil, e
	}
	if len(rows) != 1 {
		return nil, fault.New(404, "not_found", "预演场景不存在")
	}
	rows[0]["updated_at"] = timestamp(text(rows[0]["updated_at"]))
	return contracts.Read("PrevisSceneOut", rows[0])
}
func (s *Projects) outputNode(ctx context.Context, owner, projectID, nodeID string) (entityedit.Item, error) {
	c, e := s.Canvas(ctx, owner, projectID)
	if e != nil {
		return nil, e
	}
	var nodes []entityedit.Item
	if e = json.Unmarshal(c.Nodes, &nodes); e != nil {
		return nil, e
	}
	for _, n := range nodes {
		if entityedit.ID(n) == nodeID {
			return n, nil
		}
	}
	return nil, fault.New(404, "not_found", "节点不存在")
}
func (s *Projects) outputReads(ctx context.Context, projectID string, node entityedit.Item, rows []map[string]any) ([]json.RawMessage, error) {
	out := []json.RawMessage{}
	for _, r := range rows {
		switch final := r["is_final"].(type) {
		case int64:
			if final != 0 && final != 1 {
				return nil, fault.New(409, "invalid_output", "输出采用状态无效")
			}
			r["is_final"] = final == 1
		}
		if r["input_revision"] == nil && text(r["generation_task_id"]) != "" {
			var kind string
			var source, input sql.NullString
			e := s.db.QueryRowContext(ctx, `SELECT generation_kind,request_payload,input_revision FROM visual_generation_tasks WHERE project_id=? AND id=?`, projectID, text(r["generation_task_id"])).Scan(&kind, &source, &input)
			if e != nil && e != sql.ErrNoRows {
				return nil, e
			}
			if e == nil {
				raw := project.RecoverOutputInput(text(r["generation_task_id"]), entityedit.ID(node), kind, json.RawMessage(source.String), json.RawMessage(input.String), node)
				if len(raw) > 0 {
					var value any
					if e = decodeDeletion(string(raw), &value); e != nil {
						return nil, e
					}
					r["input_revision"] = value
				}
			}
		}
		r["created_at"] = timestamp(text(r["created_at"]))
		if revision, ok := r["input_revision"].(map[string]any); ok && revision["kind"] != r["kind"] {
			return nil, fault.New(409, "invalid_output", "输出与输入版本类型不一致")
		}
		v, e := contracts.Read("VisualNodeOutputOut", r)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}

const outputColumns = `id,node_id,version,kind,asset_id,inspection_asset_id,text,source,generation_task_id,input_snapshot,input_revision,is_final,CAST(created_at AS TEXT) AS created_at`

var outputJSON = map[string]bool{"input_snapshot": true, "input_revision": true}

func (s *Projects) NodeOutputs(ctx context.Context, owner, projectID, nodeID string, page, size int) (json.RawMessage, error) {
	node, e := s.outputNode(ctx, owner, projectID, nodeID)
	if e != nil {
		return nil, e
	}
	if page < 1 || size < 1 || size > 100 || page > int(^uint(0)>>1)/size {
		return nil, fault.New(422, "validation_error", "分页范围无效")
	}
	var total int
	if e = s.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_node_outputs WHERE project_id=? AND node_id=?`, projectID, nodeID).Scan(&total); e != nil {
		return nil, e
	}
	rows, e := s.rowsJSON(ctx, `SELECT `+outputColumns+` FROM visual_node_outputs WHERE project_id=? AND node_id=? ORDER BY version DESC,id LIMIT ? OFFSET ?`, outputJSON, projectID, nodeID, size, (page-1)*size)
	if e != nil {
		return nil, e
	}
	items, e := s.outputReads(ctx, projectID, node, rows)
	if e != nil {
		return nil, e
	}
	return contracts.Read("VisualNodeOutputListOut", map[string]any{"items": items, "total": total})
}
func (s *Projects) NodeOutput(ctx context.Context, owner, projectID, nodeID, id string) (json.RawMessage, error) {
	node, e := s.outputNode(ctx, owner, projectID, nodeID)
	if e != nil {
		return nil, e
	}
	rows, e := s.rowsJSON(ctx, `SELECT `+outputColumns+` FROM visual_node_outputs WHERE project_id=? AND node_id=? AND id=?`, outputJSON, projectID, nodeID, id)
	if e != nil {
		return nil, e
	}
	if len(rows) != 1 {
		return nil, fault.New(404, "not_found", "输出版本不存在")
	}
	items, e := s.outputReads(ctx, projectID, node, rows)
	if e != nil {
		return nil, e
	}
	return items[0], nil
}
