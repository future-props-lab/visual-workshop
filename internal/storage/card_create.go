package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func cardModelAsset(key *string) (string, error) {
	if key == nil {
		return "", nil
	}
	const prefix = "assets/project-models/"
	if len(*key) != len(prefix)+36+4 || (*key)[:len(prefix)] != prefix || (*key)[len(*key)-4:] != ".glb" {
		return "", fault.New(422, "visual_asset_scope", "模型素材标识无效")
	}
	id := (*key)[len(prefix) : len(prefix)+36]
	if _, err := uuid.Parse(id); err != nil {
		return "", fault.New(422, "visual_asset_scope", "模型素材标识无效")
	}
	return id, nil
}
func cardAssets(data project.CardData) ([]string, map[string]string, error) {
	kinds := map[string]string{}
	add := func(id, kind string) error {
		if old, ok := kinds[id]; ok && old != kind {
			return fault.New(422, "visual_asset_scope", "同一素材不能承担不同媒体类型")
		}
		kinds[id] = kind
		return nil
	}
	for _, id := range data.CandidateAssets {
		if err := add(id, "image"); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range []*string{data.Adopted, data.ParentAsset} {
		if id != nil {
			if err := add(*id, "image"); err != nil {
				return nil, nil, err
			}
		}
	}
	if data.Voice != nil {
		if err := add(*data.Voice, "audio"); err != nil {
			return nil, nil, err
		}
	}
	model, err := cardModelAsset(data.Model)
	if err != nil {
		return nil, nil, err
	}
	if model != "" {
		if err := add(model, "model"); err != nil {
			return nil, nil, err
		}
	}
	ids := make([]string, 0, len(kinds))
	for id := range kinds {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, kinds, nil
}
func validateCardContext(ctx context.Context, q canvasHistoryQuery, owner, projectID string, data project.CardData) error {
	if _, err := load(ctx, q, owner, projectID); err != nil {
		return err
	}
	if err := canvasAdmission(ctx, q, owner, projectID); err != nil {
		return err
	}
	inherited := false
	if data.Parent != nil {
		var raw string
		if err := q.QueryRowContext(ctx, `SELECT data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, *data.Parent).Scan(&raw); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fault.New(404, "not_found", "父设定卡不存在")
			}
			return err
		}
		var parent project.CardData
		if json.Unmarshal([]byte(raw), &parent) != nil {
			return fault.New(409, "card_invalid", "父设定卡结构无效")
		}
		if parent.Kind != data.Kind || parent.Archived || parent.Adopted == nil || data.ParentAsset == nil || *parent.Adopted != *data.ParentAsset {
			return fault.New(422, "visual_card_parent", "请选择已有采用图的同类父卡")
		}
		a, _ := json.Marshal(parent.Source)
		b, _ := json.Marshal(data.Source)
		inherited = string(a) == string(b)
	}
	if data.Source != nil && !inherited {
		if err := validateScriptReference(ctx, q, projectID, data.Source); err != nil {
			return err
		}
	}
	return nil
}

// CreateCard uses a stable operation identity and joins its receipt and file-pin
// outcome to the card transaction. No file copy or generation is performed.
func (s *Projects) CreateCard(ctx context.Context, owner, projectID, request string, data project.CardData, fresh func(context.Context) error) (json.RawMessage, error) {
	if len(request) < 1 || len(request) > 64 {
		return nil, fault.New(422, "validation_error", "设定卡操作编号无效")
	}
	if s.References == nil || s.CardFiles == nil {
		return nil, fault.New(503, "retention_unavailable", "素材引用协调器尚未连接")
	}
	if err := validateCardContext(ctx, s.db, owner, projectID, data); err != nil {
		return nil, err
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-card-create\x00"+owner+"\x00"+projectID+"\x00"+request)).String()
	scope := operations.Scope{Owner: owner, Kind: "visual", Resource: id, Request: request, Fingerprint: hex.EncodeToString(sum[:])}
	prior, found, err := operations.Lookup(ctx, s.db, scope)
	if err != nil {
		return nil, err
	}
	if found {
		return prior, nil
	}
	if err = operations.Reserve(ctx, s.db, scope); err != nil {
		return nil, err
	}
	ids, kinds, err := cardAssets(data)
	if err != nil {
		return nil, err
	}
	empty := []string{}
	change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: id, ScopeID: projectID, Expected: -1, Assets: ids, MetadataAssets: &ids, CarriedAssets: &empty}
	prepared, err := s.References.Prepare(ctx, owner, change)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (json.RawMessage, error) { s.abort(prepared); return nil, err }
	if prepared.Metadata == nil {
		return fail(fault.New(503, "retention_unconfirmed", "设定卡素材描述未确认"))
	}
	media := map[string]any{}
	for _, asset := range *prepared.Metadata {
		kind, ok := kinds[asset.ID]
		if !ok {
			continue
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
	var result json.RawMessage
	created := false
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		saved, exists, err := operations.Lookup(ctx, tx, scope)
		if err != nil {
			return err
		}
		if exists {
			result = saved
			return nil
		}
		if err = validateCardContext(ctx, tx, owner, projectID, data); err != nil {
			return err
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_asset_cards WHERE owner_user_id=?`, owner).Scan(&count); err != nil {
			return err
		}
		if count >= 500 {
			return fault.New(409, "visual_card_limit", "设定库最多可创建500张设定卡")
		}
		for _, value := range media {
			if p, ok := value.(string); ok {
				if _, err = load(ctx, tx, owner, p); err != nil {
					return err
				}
			}
		}
		var sourceProject any
		if data.Source != nil {
			sourceProject = projectID
			if data.Parent != nil {
				var inherited sql.NullString
				var parentRaw string
				if err = tx.QueryRowContext(ctx, `SELECT project_id,data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, *data.Parent).Scan(&inherited, &parentRaw); err != nil {
					return err
				}
				var parent project.CardData
				_ = json.Unmarshal([]byte(parentRaw), &parent)
				a, _ := json.Marshal(parent.Source)
				b, _ := json.Marshal(data.Source)
				if string(a) == string(b) {
					sourceProject = nil
					if inherited.Valid {
						sourceProject = inherited.String
					}
				}
			}
		}
		mediaRaw, _ := json.Marshal(media)
		if _, err = tx.ExecContext(ctx, `INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,?,?,0,?,?)`, id, owner, sourceProject, string(raw), string(mediaRaw)); err != nil {
			return err
		}
		var storedData, storedMedia string
		var storedRevision int64
		if err = tx.QueryRowContext(ctx, `SELECT data,media_projects,revision FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&storedData, &storedMedia, &storedRevision); err != nil {
			return err
		}
		if storedData != string(raw) || storedMedia != string(mediaRaw) || storedRevision != 0 {
			return fault.New(503, "card_write_unconfirmed", "设定卡写入与回读不一致")
		}
		if err = s.References.Record(ctx, tx, prepared, 0, false); err != nil {
			return err
		}
		result, err = cardRead(map[string]any{"id": id, "revision": 0, "project_id": sourceProject, "data": dataMap(raw), "media_projects": media})
		if err != nil {
			return err
		}
		if err = operations.Record(ctx, tx, scope, result); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			s.abort(prepared)
		}
		return nil, err
	}
	if !created {
		s.abort(prepared)
		return result, nil
	}
	if err = s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "设定卡已保存，素材引用仍待核对；请读取原操作")
	}
	return result, nil
}
func dataMap(raw json.RawMessage) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}
