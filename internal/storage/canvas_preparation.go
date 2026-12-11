package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type canvasPreparation struct {
	Current, Candidate    project.Canvas
	History, DeletedCards []string
	Expectations          []project.CanvasAsset
	Change                assets.ReferenceChange
}

func canvasDeletedCards(ctx context.Context, q canvasHistoryQuery, owner string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT deleted_card_ids FROM visual_card_cleanups WHERE owner_user_id=?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	removed := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var ids []string
		if json.Unmarshal([]byte(raw), &ids) != nil || ids == nil {
			return nil, fault.New(503, "canvas_card_cleanup_unconfirmed", "原设定清理记录无效")
		}
		for _, id := range ids {
			removed[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]string, 0, len(removed))
	for id := range removed {
		result = append(result, id)
	}
	slices.Sort(result)
	return result, nil
}
func canvasNodeIDs(raw json.RawMessage) ([]string, error) {
	var nodes []entityedit.Item
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, entityedit.ID(node))
	}
	return ids, nil
}
func (s *Projects) prepareCanvas(ctx context.Context, owner, id string, input project.CanvasInput) (out canvasPreparation, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.Current, err = loadCanvas(ctx, tx, owner, id)
	if err != nil {
		return out, err
	}
	if out.Current.Revision != int64(input.Expected) {
		return out, fault.Revision(int64(input.Expected), out.Current.Revision, out.Current)
	}
	normalized, err := input.NormalizeForCurrent(out.Current)
	if err != nil {
		return out, err
	}
	out.DeletedCards, err = canvasDeletedCards(ctx, tx, owner)
	if err != nil {
		return out, err
	}
	normalized, err = normalized.DetachDeletedCanvasCards(out.DeletedCards)
	if err != nil {
		return out, err
	}
	out.Candidate, err = normalized.Replacement(out.Current)
	if err != nil {
		return out, err
	}
	if err = canvasAdmission(ctx, tx, owner, id); err != nil {
		return out, err
	}
	dependencies, err := canvasDependencies(ctx, tx, owner, out.Current, out.Candidate)
	if err != nil {
		return out, err
	}
	if err = project.ValidateCanvasDependencies(out.Current, out.Candidate, dependencies); err != nil {
		return out, err
	}
	nodes, err := canvasNodeIDs(out.Candidate.Nodes)
	if err != nil {
		return out, err
	}
	out.History, err = canvasHistoryAssets(ctx, tx, owner, id, nodes, "")
	if err != nil {
		return out, err
	}
	var currentNodes, candidateNodes []entityedit.Item
	if err = json.Unmarshal(out.Current.Nodes, &currentNodes); err != nil {
		return out, err
	}
	if err = json.Unmarshal(out.Candidate.Nodes, &candidateNodes); err != nil {
		return out, err
	}
	existing, err := project.ExistingCanvasAssets(currentNodes)
	if err != nil {
		return out, err
	}
	out.Expectations, err = project.ExpectedCanvasAssets(candidateNodes)
	if err != nil {
		return out, err
	}
	used, carried, files := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, asset := range out.Expectations {
		used[asset.ID] = true
		files[asset.ID] = true
	}
	for _, asset := range out.History {
		files[asset] = true
		carried[asset] = true
	}
	for _, asset := range existing {
		if used[asset] {
			carried[asset] = true
		}
	}
	sorted := func(values map[string]bool) []string {
		result := make([]string, 0, len(values))
		for id := range values {
			result = append(result, id)
		}
		slices.Sort(result)
		return result
	}
	descriptions, history := sorted(used), sorted(carried)
	out.Change = assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "canvas", ResourceID: id, Expected: out.Current.Revision, Assets: sorted(files), MetadataAssets: &descriptions, CarriedAssets: &history}
	return out, tx.Commit()
}
func validatePreparedCanvas(p canvasPreparation, prepared retention.Prepared) error {
	if prepared.Metadata == nil {
		return fault.New(503, "retention_unconfirmed", "画布素材描述未确认")
	}
	metadata := map[string]assets.Description{}
	for _, description := range *prepared.Metadata {
		metadata[description.ID] = description
	}
	unavailable := map[string]bool{}
	for _, id := range prepared.UnavailableAssets {
		unavailable[id] = true
	}
	for _, asset := range p.Expectations {
		if unavailable[asset.ID] {
			continue
		}
		description, exists := metadata[asset.ID]
		if !exists {
			return fault.New(503, "retention_unconfirmed", "画布素材描述不完整")
		}
		if description.Kind != asset.Kind {
			return fault.New(422, "asset_kind_mismatch", "节点与素材类型不匹配")
		}
	}
	return nil
}
func recheckCanvasPreparation(ctx context.Context, tx *sql.Tx, owner string, p canvasPreparation) error {
	if err := canvasAdmission(ctx, tx, owner, p.Current.ProjectID); err != nil {
		return err
	}
	removed, err := canvasDeletedCards(ctx, tx, owner)
	if err != nil {
		return err
	}
	if !slices.Equal(removed, p.DeletedCards) {
		return fault.New(409, "canvas_dependencies_changed", "设定删除事实已变化，请重新读取画布")
	}
	facts, err := canvasDependencies(ctx, tx, owner, p.Current, p.Candidate)
	if err != nil {
		return err
	}
	if err = project.ValidateCanvasDependencies(p.Current, p.Candidate, facts); err != nil {
		return err
	}
	ids, err := canvasNodeIDs(p.Candidate.Nodes)
	if err != nil {
		return err
	}
	history, err := canvasHistoryAssets(ctx, tx, owner, p.Current.ProjectID, ids, "")
	if err != nil {
		return err
	}
	if !slices.Equal(history, p.History) {
		return fault.New(409, "canvas_dependencies_changed", "历史或进行中任务的素材引用已变化，请重新读取画布")
	}
	return nil
}
