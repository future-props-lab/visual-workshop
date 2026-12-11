package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

type CardRegroupInput struct {
	Main     string                      `json:"main_card_id"`
	Variants []string                    `json:"variant_ids"`
	Expected map[string]jsonio.Integer64 `json:"expected_revisions"`
}

type regroupRow struct {
	id       string
	revision int64
	project  sql.NullString
	data     map[string]any
	media    map[string]any
}

// RegroupCards links existing cards under one root without changing identities.
func (s *Projects) RegroupCards(ctx context.Context, owner string, input CardRegroupInput) ([]json.RawMessage, error) {
	if input.Main == "" || len(input.Variants) < 1 || len(input.Variants) > 499 || len(input.Expected) < 2 || len(input.Expected) > 500 {
		return nil, fault.New(422, "validation_error", "归组请求无效")
	}
	members := map[string]bool{input.Main: true}
	for _, id := range input.Variants {
		if id == "" {
			return nil, fault.New(422, "validation_error", "设定卡标识无效")
		}
		members[id] = true
	}
	if len(members) != len(input.Variants)+1 {
		return nil, fault.New(422, "validation_error", "主卡与变体不能重复")
	}
	if len(input.Expected) != len(members) {
		return nil, fault.New(422, "validation_error", "请提供全部卡片的当前版本")
	}
	for id, revision := range input.Expected {
		if !members[id] || revision < 0 {
			return nil, fault.New(422, "validation_error", "请提供全部卡片的当前版本")
		}
	}
	var results []json.RawMessage
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		known, err := regroupRows(ctx, tx, owner)
		if err != nil {
			return err
		}
		for id := range input.Expected {
			if _, ok := known[id]; !ok {
				return fault.New(404, "not_found", "设定卡不存在")
			}
		}
		for id, revision := range input.Expected {
			if known[id].revision != int64(revision) {
				return fault.New(409, "visual_card_conflict", "设定卡已在其他窗口更新")
			}
		}
		parent := known[input.Main]
		adopted := fieldString(parent.data, "adopted_asset_id")
		if fieldString(parent.data, "parent_id") != "" || cardArchived(parent.data) || adopted == "" {
			return fault.New(422, "visual_card_parent", "请选择已有采用图的有效主卡")
		}
		variants := map[string]bool{}
		for _, id := range input.Variants {
			variants[id] = true
		}
		for _, row := range known {
			if pid := fieldString(row.data, "parent_id"); pid != "" && variants[pid] && !variants[row.id] {
				return fault.New(422, "visual_card_parent", "请同时选择待归组卡的全部变体")
			}
		}
		for _, id := range input.Variants {
			card := known[id]
			if fieldString(card.data, "kind") != fieldString(parent.data, "kind") || cardArchived(card.data) {
				return fault.New(422, "visual_card_parent", "只能归组同类有效设定卡")
			}
			if fieldString(card.data, "parent_id") == input.Main && fieldString(card.data, "parent_asset_id") == adopted {
				continue
			}
			retained := map[string]bool{}
			for _, key := range []string{"adopted_asset_id", "voice_asset_id"} {
				if value := fieldString(card.data, key); value != "" {
					retained[value] = true
				}
			}
			if list, ok := card.data["candidate_asset_ids"].([]any); ok {
				for _, value := range list {
					if id, ok := value.(string); ok {
						retained[id] = true
					}
				}
			}
			if key := fieldString(card.data, "model_asset_key"); key != "" {
				if model, err := cardModelAsset(&key); err == nil && model != "" {
					retained[model] = true
				}
			}
			media := map[string]any{}
			for key, value := range card.media {
				if retained[key] {
					media[key] = value
				}
			}
			media[adopted] = parent.media[adopted]
			data := map[string]any{}
			for key, value := range card.data {
				data[key] = value
			}
			data["parent_id"] = input.Main
			data["parent_asset_id"] = adopted
			raw, err := json.Marshal(data)
			if err != nil {
				return err
			}
			mediaRaw, err := json.Marshal(media)
			if err != nil {
				return err
			}
			next := card.revision + 1
			res, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,media_projects=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), string(mediaRaw), next, owner, id, card.revision)
			if err != nil {
				return err
			}
			changed, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if changed != 1 {
				return fault.New(409, "visual_card_conflict", "设定卡已在其他窗口更新")
			}
			card.data, card.media, card.revision = data, media, next
		}
		results = make([]json.RawMessage, 0, len(input.Variants)+1)
		for _, id := range append([]string{input.Main}, input.Variants...) {
			row, err := regroupCard(known[id])
			if err != nil {
				return err
			}
			results = append(results, row)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

func regroupRows(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, owner string) (map[string]*regroupRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*regroupRow{}
	for rows.Next() {
		var id, raw, media string
		row := &regroupRow{}
		if err := rows.Scan(&id, &row.revision, &row.project, &raw, &media); err != nil {
			return nil, err
		}
		row.id = id
		if err := json.Unmarshal([]byte(raw), &row.data); err != nil {
			return nil, fault.New(409, "card_invalid", "原设定卡结构无效，请保留原件后核对")
		}
		if err := json.Unmarshal([]byte(media), &row.media); err != nil {
			return nil, fault.New(409, "card_invalid", "原设定卡素材记录无效，请保留原件后核对")
		}
		out[id] = row
	}
	return out, rows.Err()
}

func regroupCard(row *regroupRow) (json.RawMessage, error) {
	data := map[string]any{}
	for key, value := range row.data {
		data[key] = value
	}
	var project any
	if row.project.Valid {
		project = row.project.String
	}
	return cardRead(map[string]any{"id": row.id, "revision": row.revision, "project_id": project, "data": data, "media_projects": row.media})
}

func cardArchived(data map[string]any) bool {
	archived, _ := data["archived"].(bool)
	return archived
}
