package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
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

	return nil
}

func (s *Projects) PutCanvas(ctx context.Context, owner, id string, input project.CanvasInput, fresh func(context.Context) error) (project.Canvas, error) {
	return s.putCanvas(ctx, owner, id, input, fresh, nil)
}

// complete joins a provider-owned operation receipt to the canvas/output/ref
// transaction. It cannot publish a receipt for a canvas that rolled back.
func (s *Projects) putCanvas(ctx context.Context, owner, id string, input project.CanvasInput, fresh func(context.Context) error, complete func(context.Context, *sql.Tx, project.Canvas, string) error) (project.Canvas, error) {
	plan, err := s.prepareCanvas(ctx, owner, id, input)
	if err != nil {
		return project.Canvas{}, err
	}
	current, candidate := plan.Current, plan.Candidate
	if s.References == nil {
		return project.Canvas{}, fault.New(503, "retention_unavailable", "素材引用协调器尚未连接")
	}
	prepared, err := s.References.PrepareNew(ctx, owner, plan.Change)
	if err != nil {
		if latest, readErr := s.Canvas(ctx, owner, id); readErr == nil && latest.Revision != current.Revision {
			return project.Canvas{}, fault.Revision(current.Revision, latest.Revision, latest)
		}
		var problem *fault.Error
		if errors.As(err, &problem) {
			if problem.Code == "canvas_asset_scope" {
				return project.Canvas{}, fault.New(422, "scope_mismatch", "节点素材不属于当前项目")
			}
			if problem.Status == 404 {
				return project.Canvas{}, fault.New(422, "asset_not_found", "节点素材不存在")
			}
			if problem.Status == 409 {
				return project.Canvas{}, fault.New(503, "retention_unconfirmed", "素材引用状态未核验")
			}
		}
		return project.Canvas{}, err
	}
	if err := validatePreparedCanvas(plan, prepared); err != nil {
		s.References.AbortUnused(prepared)
		return project.Canvas{}, err
	}
	if err := fresh(ctx); err != nil {
		s.References.AbortUnused(prepared)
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
		if err := recheckCanvasPreparation(ctx, tx, owner, plan); err != nil {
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
		if err := registerCanvasUploads(ctx, tx, latest, &candidate); err != nil {
			return err
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_canvas_documents SET nodes=? WHERE project_id=? AND revision=?`, string(candidate.Nodes), id, candidate.Revision); err != nil {
			return err
		}
		if err := removeCanvasNodes(ctx, tx, owner, latest, candidate); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, prepared, candidate.Revision, false); err != nil {
			return err
		}
		if complete != nil {
			if err := complete(ctx, tx, candidate, prepared.RequestID); err != nil {
				return err
			}
		}
		actual, err := loadCanvas(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		expectedJSON, _ := json.Marshal(candidate)
		actualJSON, _ := json.Marshal(actual)
		if !bytes.Equal(expectedJSON, actualJSON) {
			return fault.New(503, "canvas_write_unconfirmed", "画布写入与回读不一致；未确认完成")
		}
		result = candidate
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			s.References.AbortUnused(prepared)
		}
		return project.Canvas{}, err
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "画布已保存，素材引用仍待核对；请读取当前画布")
	}
	return result, nil
}
