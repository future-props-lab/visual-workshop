package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/future-props-lab/fpl-core/apphost/assets"
	"github.com/future-props-lab/fpl-kit/entityedit"
	"github.com/future-props-lab/fpl-kit/fault"
	"github.com/future-props-lab/fpl-kit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

// canvasAdmission keeps external authorization and Assets preparation outside
// the business transaction. Local fences are checked again inside that TX.
func canvasAdmission(ctx context.Context, q query, owner, id string) error {
	var reserved bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_segment_handoffs WHERE owner_user_id=? AND project_id=? AND state IN ('prepared','commit'))`, owner, id).Scan(&reserved); err != nil {
		return err
	}
	if reserved {
		return fault.New(409, "segment_target_reserved", "目标画布正在接收分段")
	}
	var mediaState bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_node_outputs WHERE project_id=?) OR EXISTS(SELECT 1 FROM visual_generation_tasks WHERE project_id=? AND status IN ('queued','submitting','pending','processing')) OR EXISTS(SELECT 1 FROM visual_generation_batches WHERE project_id=? AND status IN ('queued','processing'))`, id, id, id).Scan(&mediaState); err != nil {
		return err
	}
	if mediaState {
		return fault.New(503, "canvas_history_editor_unavailable", "画布的历史输出或生成引用保护仍待接入；原画布未改动")
	}
	return nil
}

func validateCanvasCards(ctx context.Context, q query, owner string, current, candidate project.Canvas) error {
	for _, id := range candidate.Cards {
		if slices.Contains(current.Cards, id) {
			continue
		}
		var raw string
		err := q.QueryRowContext(ctx, `SELECT data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&raw)
		if err == sql.ErrNoRows {
			return fault.New(422, "invalid_design_card", "设定卡不可用或已归档")
		}
		if err != nil {
			return err
		}
		var data map[string]any
		if json.Unmarshal([]byte(raw), &data) != nil {
			return errors.New("原设定卡数据无效")
		}
		if data["archived"] == true {
			return fault.New(422, "invalid_design_card", "设定卡不可用或已归档")
		}
	}
	return nil
}

func (s *Projects) PutCanvas(ctx context.Context, owner, id string, input project.CanvasInput, fresh func(context.Context) error) (project.Canvas, error) {
	current, err := s.Canvas(ctx, owner, id)
	if err != nil {
		return project.Canvas{}, err
	}
	if current.Revision != int64(input.Expected) {
		return project.Canvas{}, fault.Revision(int64(input.Expected), current.Revision, current)
	}
	candidate, err := input.Replacement(current)
	if err != nil {
		return project.Canvas{}, err
	}
	if s.References == nil {
		return project.Canvas{}, fault.New(503, "retention_unavailable", "素材引用协调器尚未连接")
	}
	if err := canvasAdmission(ctx, s.db, owner, id); err != nil {
		return project.Canvas{}, err
	}
	if err := validateCanvasCards(ctx, s.db, owner, current, candidate); err != nil {
		return project.Canvas{}, err
	}
	prepared, err := s.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "canvas", ResourceID: id, Expected: current.Revision, Assets: []string{}})
	if err != nil {
		if latest, readErr := s.Canvas(ctx, owner, id); readErr == nil && latest.Revision != current.Revision {
			return project.Canvas{}, fault.Revision(current.Revision, latest.Revision, latest)
		}
		return project.Canvas{}, err
	}
	if err := fresh(ctx); err != nil {
		s.abort(prepared)
		return project.Canvas{}, err
	}
	var result project.Canvas
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		latest, err := loadCanvas(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if latest.Revision != current.Revision {
			return fault.Revision(current.Revision, latest.Revision, latest)
		}
		if err := canvasAdmission(ctx, tx, owner, id); err != nil {
			return err
		}
		if err := validateCanvasCards(ctx, tx, owner, latest, candidate); err != nil {
			return err
		}
		candidate.Revision = latest.Revision + 1
		candidate.Updated = stamp()
		cards, err := json.Marshal(candidate.Cards)
		if err != nil {
			return err
		}
		changed, err := tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,edges=?,categories=?,groups=?,project_card_ids=?,revision=?,updated_at=? WHERE project_id=? AND revision=?`, string(candidate.Nodes), string(candidate.Edges), string(candidate.Categories), string(candidate.Groups), string(cards), candidate.Revision, candidate.Updated, id, latest.Revision)
		if err != nil {
			return err
		}
		n, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fault.New(409, "revision_conflict", "画布版本已更新")
		}
		var oldNodes, newNodes []entityedit.Item
		if err := json.Unmarshal(latest.Nodes, &oldNodes); err != nil {
			return err
		}
		if err := json.Unmarshal(candidate.Nodes, &newNodes); err != nil {
			return err
		}
		present := map[string]bool{}
		for _, node := range newNodes {
			present[entityedit.ID(node)] = true
		}
		for _, node := range oldNodes {
			if !present[entityedit.ID(node)] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM visual_node_acceptance_bindings WHERE owner_user_id=? AND project_id=? AND node_id=?`, owner, id, entityedit.ID(node)); err != nil {
					return err
				}
			}
		}
		if err := s.References.Record(ctx, tx, prepared, candidate.Revision, false); err != nil {
			return err
		}
		result = candidate
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			s.abort(prepared)
		}
		return project.Canvas{}, err
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "画布已保存，素材引用仍待核对；请读取当前画布")
	}
	return result, nil
}
