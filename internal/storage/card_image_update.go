package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func cardStableFields(data project.CardData) project.CardData {
	data.Title = ""
	data.Design = ""
	data.Adopted = nil
	data.CandidateAssets = nil
	return data
}

func (s *Projects) PutCardImages(ctx context.Context, owner, projectID, id string, in project.CardImageUpdate, fresh func(context.Context) error) (json.RawMessage, error) {
	if s.References == nil || s.CardFiles == nil {
		return nil, fault.New(503, "retention_unavailable", "素材引用协调器尚未连接")
	}
	var previous project.CardData
	var sourceProject sql.NullString
	check := func(q canvasHistoryQuery) error {
		current, err := loadCanvas(ctx, q, owner, projectID)
		if err != nil {
			return err
		}
		if err = canvasAdmission(ctx, q, owner, projectID); err != nil {
			return err
		}
		if !slices.Contains(current.Cards, id) {
			return fault.New(422, "project_card_required", "请先将设定卡收录到当前项目")
		}
		var raw string
		var rev int64
		err = q.QueryRowContext(ctx, `SELECT data,revision,project_id FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&raw, &rev, &sourceProject)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(404, "not_found", "设定卡不存在")
		}
		if err != nil {
			return err
		}
		if rev != int64(in.Expected) {
			return fault.New(409, "visual_card_conflict", "设定卡已更新，请保留草稿并重新读取")
		}
		if json.Unmarshal([]byte(raw), &previous) != nil {
			return fault.New(409, "card_invalid", "原设定卡结构无效")
		}
		if !reflect.DeepEqual(cardStableFields(previous), cardStableFields(in.Data)) {
			return fault.New(422, "visual_card_update_scope", "此接口仅更新名称、描述、候选图片与采用图；保留角色类型、来源及父子关系")
		}
		if previous.Archived {
			return fault.New(409, "card_archived", "归档设定卡不能更新采用图")
		}
		if in.Data.Adopted != nil && !slices.Contains(in.Data.CandidateAssets, *in.Data.Adopted) {
			return fault.New(422, "visual_card_reference", "采用图必须在候选图片中")
		}
		if !slices.ContainsFunc(previous.CandidateAssets, func(a string) bool { return !slices.Contains(in.Data.CandidateAssets, a) }) {
			return nil
		}
		return fault.New(422, "visual_card_history", "更新采用图须保留已有候选图片")
	}
	if err := check(s.db); err != nil {
		return nil, err
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	ids, kinds, err := cardAssets(in.Data)
	if err != nil {
		return nil, err
	}
	empty := []string{}
	change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: id, ScopeID: projectID, Expected: int64(in.Expected), Assets: ids, MetadataAssets: &ids, CarriedAssets: &empty}
	prepared, err := s.References.Prepare(ctx, owner, change)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (json.RawMessage, error) { s.abort(prepared); return nil, err }
	if prepared.Metadata == nil {
		return fail(fault.New(503, "retention_unconfirmed", "设定卡素材描述未确认"))
	}
	media := map[string]any{}
	for _, a := range *prepared.Metadata {
		kind, ok := kinds[a.ID]
		if !ok {
			continue
		}
		if kind == "model" && a.MIMEType != "model/gltf-binary" || kind != "model" && a.Kind != kind {
			return fail(fault.New(422, "visual_asset_scope", "设定卡素材类型不符"))
		}
		original, e := s.CardFiles.Describe(ctx, owner, a.ID)
		if e != nil {
			return fail(e)
		}
		if original.Revision != a.Revision {
			return fail(fault.New(409, "visual_asset_scope", "设定卡素材已更新，请重新读取"))
		}
		media[a.ID] = nil
		if original.ProjectID.Valid {
			media[a.ID] = original.ProjectID.String
		}
	}
	if len(media) != len(ids) {
		return fail(fault.New(503, "retention_unconfirmed", "设定卡素材描述不完整"))
	}
	if err = fresh(ctx); err != nil {
		return fail(err)
	}
	raw, _ := json.Marshal(in.Data)
	mediaRaw, _ := json.Marshal(media)
	next := int64(in.Expected) + 1
	var result json.RawMessage
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		for _, v := range media {
			if p, ok := v.(string); ok {
				if _, err := load(ctx, tx, owner, p); err != nil {
					return err
				}
			}
		}
		changed, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,media_projects=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), string(mediaRaw), next, owner, id, int64(in.Expected))
		if err != nil {
			return err
		}
		n, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fault.New(409, "visual_card_conflict", "设定卡已更新")
		}
		var saved, storedMedia string
		var rev int64
		if err = tx.QueryRowContext(ctx, `SELECT data,media_projects,revision FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&saved, &storedMedia, &rev); err != nil {
			return err
		}
		if saved != string(raw) || storedMedia != string(mediaRaw) || rev != next {
			return fault.New(503, "card_write_unconfirmed", "设定卡写入与回读不一致")
		}
		if err = s.References.Record(ctx, tx, prepared, next, false); err != nil {
			return err
		}
		var source any
		if sourceProject.Valid {
			source = sourceProject.String
		}
		result, err = cardRead(map[string]any{"id": id, "revision": next, "project_id": source, "data": dataMap(raw), "media_projects": media})
		return err
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			s.abort(prepared)
		}
		return nil, err
	}
	if err = s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "设定卡已保存，素材引用仍待核对；请回读当前卡片")
	}
	return result, nil
}
