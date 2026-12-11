package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// Archiving is visibility-only: retain all original media and immutable refs.
func (s *Projects) ArchiveCards(ctx context.Context, owner string, in project.CardArchiveInput, fresh func(context.Context) error) (json.RawMessage, error) {
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(in.Expected))
	for id := range in.Expected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	result := []json.RawMessage{}
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		type row struct {
			id     string
			rev    int64
			source sql.NullString
			data   map[string]any
			media  map[string]any
		}
		rows := []row{}
		for _, id := range ids {
			r := row{id: id}
			var data, media string
			err := tx.QueryRowContext(ctx, `SELECT revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&r.rev, &r.source, &data, &media)
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "设定卡不存在")
			}
			if err != nil {
				return err
			}
			if r.rev != int64(in.Expected[id]) {
				return fault.New(409, "visual_card_cleanup_changed", "设定卡已更新，请重新读取后归档")
			}
			if json.Unmarshal([]byte(data), &r.data) != nil || json.Unmarshal([]byte(media), &r.media) != nil {
				return fault.New(409, "card_invalid", "设定卡结构无效")
			}
			rows = append(rows, r)
		}
		if err := fresh(ctx); err != nil {
			return err
		}
		for _, r := range rows {
			old, _ := r.data["archived"].(bool)
			if old != in.Archived {
				r.data["archived"] = in.Archived
				raw, _ := json.Marshal(r.data)
				next := r.rev + 1
				changed, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), next, owner, r.id, r.rev)
				if err != nil {
					return err
				}
				n, err := changed.RowsAffected()
				if err != nil {
					return err
				}
				if n != 1 {
					return fault.New(409, "visual_card_cleanup_changed", "设定卡已更新")
				}
				r.rev = next
			}
			var source any
			if r.source.Valid {
				source = r.source.String
			}
			view, err := cardRead(map[string]any{"id": r.id, "revision": r.rev, "project_id": source, "data": r.data, "media_projects": r.media})
			if err != nil {
				return err
			}
			result = append(result, view)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
