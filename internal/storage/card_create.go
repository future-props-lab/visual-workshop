package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"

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
func createCardContext(ctx context.Context, q canvasHistoryQuery, owner, projectID string, data *project.CardData, source *sql.NullString) error {
	if projectID != "" {
		if _, err := load(ctx, q, owner, projectID); err != nil {
			return err
		}
		if err := canvasAdmission(ctx, q, owner, projectID); err != nil {
			return err
		}
	}
	inherited := false
	if data.Parent != nil {
		var raw string
		if err := q.QueryRowContext(ctx, `SELECT data,project_id FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, *data.Parent).Scan(&raw, source); err != nil {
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
		if data.InheritVoice {
			data.Voice = parent.Voice
		}
		inherited = data.Source != nil && reflect.DeepEqual(parent.Source, data.Source)
	}
	if !inherited {
		*source = sql.NullString{}
	}
	if data.Source != nil && !inherited {
		if projectID == "" {
			return fault.New(422, "visual_card_source", "请从来源项目的剧本提取设定")
		}
		*source = sql.NullString{String: projectID, Valid: true}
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
	if len(data.CandidateTasks) > 0 {
		return nil, fault.New(422, "visual_card_reference", "候选任务须通过设定卡生成")
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if data.InheritVoice {
		// Omitted and explicitly cleared voices are distinct creation intents.
		raw = append(raw, "\x00inherit-voice"...)
	}
	sum := sha256.Sum256(raw)
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-card-create\x00"+owner+"\x00"+projectID+"\x00"+request)).String()
	scope := operations.Scope{Owner: owner, Kind: "visual", Resource: id, Request: request, Fingerprint: hex.EncodeToString(sum[:])}
	prior, found, err := cardReceipt(ctx, s.db, scope, 0)
	if err != nil {
		return nil, err
	}
	if found {
		return prior, nil
	}

	original := data
	var source sql.NullString
	if err = createCardContext(ctx, s.db, owner, projectID, &data, &source); err != nil {
		return nil, err
	}
	write := cardWrite{owner: owner, projectID: projectID, id: id, expected: -1, data: data, source: source, receipt: &scope}
	return s.writeCard(ctx, write, fresh, func(tx *sql.Tx) error {
		var verified sql.NullString
		if err := createCardContext(ctx, tx, owner, projectID, &original, &verified); err != nil {
			return err
		}
		if verified != source || !reflect.DeepEqual(data, original) {
			return fault.New(409, "visual_card_parent", "父设定卡已更新，请重新读取")
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_asset_cards WHERE owner_user_id=?`, owner).Scan(&count); err != nil {
			return err
		}
		if count >= 500 {
			return fault.New(409, "visual_card_limit", "设定库最多可创建500张设定卡")
		}
		return nil
	})
}
func dataMap(raw json.RawMessage) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}
