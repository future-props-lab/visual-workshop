package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type cardWrite struct {
	owner, projectID, id string
	expected             int64
	data                 project.CardData
	source               sql.NullString
	receipt              *operations.Scope
	synchronize          bool
	emptyPrevious        bool
}

// Return a receipt only while it still describes the current card. The same
// check also covers another writer completing the operation during Prepare.
func cardReceipt(ctx context.Context, q settingQuery, scope operations.Scope, revision int64) (json.RawMessage, bool, error) {
	prior, found, err := operations.Lookup(ctx, q, scope)
	if err != nil || !found {
		return nil, false, err
	}
	var saved int64
	err = q.QueryRowContext(ctx, "SELECT revision FROM visual_asset_cards WHERE owner_user_id=? AND id=?", scope.Owner, scope.Resource).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) || err == nil && saved != revision {
		return nil, false, fault.New(409, "visual_card_conflict", "设定卡已再次更新或移除，请重新读取")
	}
	if err != nil {
		return nil, false, err
	}
	return prior, true, nil
}

// Authorize and pin the exact selected originals before entering the local
// transaction. Recheck the scope, confirmation and card revision under the lock.
func (s *Projects) writeCard(ctx context.Context, c cardWrite, fresh func(context.Context) error, check func(*sql.Tx) error) (json.RawMessage, error) {
	owner, id := c.owner, c.id
	if s.References == nil || s.CardFiles == nil {
		return nil, fault.New(503, "retention_unavailable", "素材引用协调器尚未连接")
	}
	if c.receipt != nil {
		if err := operations.Reserve(ctx, s.db, *c.receipt); err != nil {
			return nil, err
		}
	}
	scope := c.projectID
	if scope == "" {
		scope = id
	}
	ids, kinds, err := cardAssets(c.data)
	if err != nil {
		return nil, err
	}
	empty := []string{}
	change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: id, ScopeID: scope, Expected: c.expected, Assets: ids, MetadataAssets: &ids, CarriedAssets: &empty}
	prepared, err := s.References.Prepare(ctx, owner, change)
	// Cards created from project settings have no native file ledger yet.
	var problem *fault.Error
	if c.emptyPrevious && errors.As(err, &problem) && problem.Code == "reference_projection_required" {
		change.Expected = -1
		change.RequestID = uuid.NewString()
		prepared, err = s.References.Prepare(ctx, owner, change)
	}
	if err != nil {
		return nil, err
	}
	fail := func(err error) (json.RawMessage, error) { s.abort(prepared); return nil, err }
	if prepared.Metadata == nil || len(*prepared.Metadata) != len(ids) {
		return fail(fault.New(503, "retention_unconfirmed", "设定卡素材描述未确认"))
	}
	media := map[string]any{}
	for _, asset := range *prepared.Metadata {
		kind, ok := kinds[asset.ID]
		if !ok {
			return fail(fault.New(503, "retention_unconfirmed", "素材描述与选择不符"))
		}
		if (kind == "model" && asset.MIMEType != "model/gltf-binary") || (kind != "model" && asset.Kind != kind) {
			return fail(fault.New(422, "visual_asset_scope", "设定卡素材类型不符"))
		}
		original, err := s.CardFiles.Describe(ctx, owner, asset.ID)
		if err != nil {
			return fail(err)
		}
		if original.Revision != asset.Revision {
			return fail(fault.New(409, "visual_asset_scope", "设定卡素材已更新，请重新读取"))
		}
		media[asset.ID] = nil
		if original.ProjectID.Valid {
			media[asset.ID] = original.ProjectID.String
		}
	}
	if len(media) != len(ids) {
		return fail(fault.New(503, "retention_unconfirmed", "设定卡素材描述不完整"))
	}
	if err = fresh(ctx); err != nil {
		return fail(err)
	}

	raw, err := json.Marshal(c.data)
	if err != nil {
		return fail(err)
	}
	mediaRaw, _ := json.Marshal(media)
	next := c.expected + 1
	var result json.RawMessage
	written := false
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if c.receipt != nil {
			saved, exists, e := cardReceipt(ctx, tx, *c.receipt, next)
			if e != nil {
				return e
			}
			if exists {
				result = saved
				return nil
			}
		}
		if err := check(tx); err != nil {
			return err
		}
		for _, value := range media {
			if p, ok := value.(string); ok {
				if _, err := load(ctx, tx, owner, p); err != nil {
					return err
				}
			}
		}
		if c.expected < 0 {
			_, err := tx.ExecContext(ctx, `INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,?,?,0,?,?)`, id, owner, c.source, string(raw), string(mediaRaw))
			if err != nil {
				return err
			}
		} else {
			changed, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,media_projects=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), string(mediaRaw), next, owner, id, c.expected)
			if err != nil {
				return err
			}
			if n, e := changed.RowsAffected(); e != nil {
				return e
			} else if n != 1 {
				return fault.New(409, "visual_card_conflict", "设定卡已更新")
			}
		}
		var storedData, storedMedia string
		var storedRevision int64
		var source sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT data,media_projects,revision,project_id FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&storedData, &storedMedia, &storedRevision, &source); err != nil {
			return err
		}
		if storedData != string(raw) || storedMedia != string(mediaRaw) || storedRevision != next || source != c.source {
			return fault.New(503, "card_write_unconfirmed", "设定卡写入与回读不一致")
		}
		settings := ProjectSettings{Projects: s}
		if c.synchronize {
			changes, e := settings.synchronize(ctx, tx, owner, cardRecord{ID: id, Data: dataMap(raw)})
			if e != nil {
				return e
			}
			if e = settings.rewriteMany(ctx, tx, changes); e != nil {
				return e
			}
		}
		if err := s.References.Record(ctx, tx, prepared, next, false); err != nil {
			return err
		}
		var e error
		result, e = settings.cardOut(ctx, tx, owner, id)
		if e != nil {
			return e
		}
		if c.receipt != nil {
			if e = operations.Record(ctx, tx, *c.receipt, result); e != nil {
				return e
			}
		}
		if e = fresh(ctx); e != nil {
			return e
		}
		written = true
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			s.abort(prepared)
		}
		return nil, err
	}
	if !written {
		s.abort(prepared)
		return result, nil
	}
	if err = s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "设定卡已保存，素材引用仍待核对；请回读当前卡片")
	}
	return result, nil
}
