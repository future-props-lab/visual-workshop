package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

type ReferenceImages struct {
	Projects  *Projects
	Originals *assets.Store
}

type ReferenceImageInput struct {
	RequestID string  `json:"request_id"`
	Expected  *int64  `json:"expected_revision"`
	AssetID   string  `json:"asset_id"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	ReuseCard *string `json:"reuse_card_id"`
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

type referenceCard struct {
	ID       string
	Revision int64
	Data     map[string]any
	Media    any
	InList   bool
}

func (s ReferenceImages) Register(ctx context.Context, owner, projectID string, input ReferenceImageInput, fresh func(context.Context) error) (map[string]any, error) {
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	if input.RequestID == "" || len(input.RequestID) > 64 || input.Expected == nil || *input.Expected < 0 || input.AssetID == "" {
		return nil, fault.New(422, "validation_error", "参考图登记请求无效")
	}
	if input.Kind != "character" && input.Kind != "scene" && input.Kind != "prop" {
		return nil, fault.New(422, "validation_error", "参考图设定类型无效")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 120 {
		return nil, fault.New(422, "validation_error", "参考图标题无效")
	}
	if s.Originals == nil || fresh == nil {
		return nil, fault.New(503, "reference_image_unavailable", "图片原件暂不可读，请重试")
	}
	image, err := s.Originals.Describe(ctx, owner, input.AssetID)
	if err != nil || !image.ProjectID.Valid || image.ProjectID.String != projectID || image.Kind != "image" {
		return nil, fault.New(422, "reference_image_project_scope", "请选择当前项目的图片")
	}
	identities, err := s.Originals.ContentIdentities(ctx, owner, []string{input.AssetID}, assets.VisualProject, fresh)
	if err != nil || len(identities.Items) != 1 || identities.Items[0].AssetID != input.AssetID {
		return nil, fault.New(503, "reference_image_unavailable", "图片原件暂不可读，请重试")
	}
	identity := identities.Items[0]
	equivalent := append([]string{input.AssetID}, identity.EquivalentIDs...)
	slices.Sort(equivalent)
	equivalent = slices.Compact(equivalent)

	body := map[string]any{"request_id": input.RequestID, "expected_revision": 0, "asset_id": input.AssetID, "kind": input.Kind, "title": title, "reuse_card_id": input.ReuseCard}
	rawBody, _ := json.Marshal(body)
	scope := operations.Scope{Owner: owner, Kind: "visual", Resource: projectID, Request: digest("reference-image:" + input.RequestID), Fingerprint: digest(string(rawBody))}
	contentKey := digest("reference-image-content:" + input.Kind + ":" + identity.ContentKey)
	pin := operations.Scope{Owner: owner, Kind: "visual", Resource: projectID, Request: contentKey, Fingerprint: identity.ContentKey}

	value, stale, err := s.write(ctx, owner, projectID, input, title, equivalent, scope, pin, false)
	if err != nil {
		return nil, err
	}
	if value != nil {
		return value, nil
	}
	if !stale {
		if err := operations.Reserve(ctx, s.Projects.db, scope); err != nil {
			return nil, err
		}
		if err := operations.Reserve(ctx, s.Projects.db, pin); err != nil {
			return nil, err
		}
		value, stale, err = s.write(ctx, owner, projectID, input, title, equivalent, scope, pin, true)
		if err != nil {
			return nil, err
		}
	}
	if stale {
		_ = value
		current, loadErr := s.Projects.Canvas(ctx, owner, projectID)
		if loadErr != nil {
			return nil, loadErr
		}
		raw, _ := json.Marshal(current)
		return nil, &fault.Error{Status: 409, Code: "canvas_revision_conflict", Detail: "项目已更新，请保留草稿并重新读取", Current: raw, ExpectedRevision: input.Expected}
	}
	return value, nil
}

// write validates the request in a read-only pass and performs it when
// persisted. A nil result without error reports a stale canvas revision.
func (s ReferenceImages) write(ctx context.Context, owner, projectID string, input ReferenceImageInput, title string, equivalent []string, scope, pin operations.Scope, persist bool) (map[string]any, bool, error) {
	var value map[string]any
	stale := false
	err := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		projectCards, revision, err := canvasCards(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if previous, found, err := operations.Lookup(ctx, tx, scope); err != nil {
			return err
		} else if found {
			var stored struct {
				Card   json.RawMessage `json:"card"`
				Reused bool            `json:"reused"`
			}
			var cardID string
			if json.Unmarshal(previous, &stored) != nil {
				cardID = ""
			} else {
				var card map[string]any
				if json.Unmarshal(stored.Card, &card) == nil {
					cardID, _ = card["id"].(string)
				}
			}
			raw, err := loadCard(ctx, tx, owner, cardID, projectCards)
			if err != nil {
				return fault.New(409, "reference_image_removed", "已登记的卡片已从项目移除或归档，请重新选择")
			}
			value = map[string]any{"card": raw, "project_card_ids": projectCards, "revision": revision, "reused": stored.Reused}
			return nil
		}
		if revision != *input.Expected {
			stale = true
			return nil
		}
		cards, err := loadCards(ctx, tx, owner, projectCards)
		if err != nil {
			return err
		}
		matches := []referenceCard{}
		for _, card := range cards {
			if card.InList && card.Data["kind"] == input.Kind && card.Data["archived"] != true {
				if adopted, _ := card.Data["adopted_asset_id"].(string); slices.Contains(equivalent, adopted) {
					matches = append(matches, card)
				}
			}
		}
		pinned, found, err := operations.Lookup(ctx, tx, pin)
		if err != nil {
			return err
		}
		if found {
			var pointer struct {
				CardID  string `json:"card_id"`
				AssetID string `json:"asset_id"`
			}
			if json.Unmarshal(pinned, &pointer) == nil {
				for _, card := range cards {
					if card.ID != pointer.CardID || !card.InList || card.Data["kind"] != input.Kind || card.Data["archived"] == true {
						continue
					}
					if card.Data["adopted_asset_id"] == pointer.AssetID && !slices.ContainsFunc(matches, func(item referenceCard) bool { return item.ID == card.ID }) {
						matches = append(matches, card)
					}
				}
			}
		}
		var chosen *referenceCard
		if input.ReuseCard != nil && *input.ReuseCard != "" {
			for index := range matches {
				if matches[index].ID == *input.ReuseCard {
					chosen = &matches[index]
					break
				}
			}
			if chosen == nil {
				return fault.New(422, "reference_image_choice_invalid", "所选卡片不属于项目或图片内容已变化")
			}
		} else if len(matches) > 1 {
			return fault.New(409, "reference_image_choice_required", "项目中有多张同内容同类卡，请选择要关联的卡片")
		} else if len(matches) == 1 {
			chosen = &matches[0]
		}
		reused := chosen != nil
		if !persist {
			return nil
		}
		if chosen == nil {
			if len(cards) >= 500 {
				return fault.New(409, "visual_card_limit", "设定库最多可创建 500 张设定卡")
			}
			data := map[string]any{"kind": input.Kind, "title": title, "adopted_asset_id": input.AssetID}
			media := map[string]any{input.AssetID: projectID}
			encoded, _ := json.Marshal(data)
			mediaEncoded, _ := json.Marshal(media)
			id := uuid.NewString()
			if _, err := tx.ExecContext(ctx, `INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,?,NULL,0,?,?)`, id, owner, string(encoded), string(mediaEncoded)); err != nil {
				return err
			}
			chosen = &referenceCard{ID: id, Data: data, Media: media, InList: true}
			projectCards = append(projectCards, id)
			ids, _ := json.Marshal(projectCards)
			revision++
			if _, err := tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET project_card_ids=?,revision=?,updated_at=? WHERE project_id=?`, string(ids), revision, stamp(), projectID); err != nil {
				return err
			}
		}
		raw, err := cardRead(map[string]any{"id": chosen.ID, "revision": chosen.Revision, "project_id": nil, "data": chosen.Data, "media_projects": chosen.Media})
		if err != nil {
			return err
		}
		if !found {
			if err := operations.Record(ctx, tx, pin, map[string]any{"card_id": chosen.ID, "asset_id": chosen.Data["adopted_asset_id"]}); err != nil {
				return err
			}
		}
		value = map[string]any{"card": raw, "project_card_ids": projectCards, "revision": revision, "reused": reused}
		return operations.Record(ctx, tx, scope, value)
	})
	if err != nil {
		return nil, false, err
	}
	return value, stale, nil
}

func canvasCards(ctx context.Context, tx *sql.Tx, projectID string) ([]string, int64, error) {
	var cardsRaw string
	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT project_card_ids,revision FROM visual_canvas_documents WHERE project_id=?`, projectID).Scan(&cardsRaw, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, fault.New(404, "not_found", "项目画布不存在")
		}
		return nil, 0, err
	}
	var cards []string
	if json.Unmarshal([]byte(cardsRaw), &cards) != nil {
		return nil, 0, fault.New(409, "canvas_invalid", "原画布设定卡列表无效")
	}
	return cards, revision, nil
}

func loadCards(ctx context.Context, tx *sql.Tx, owner string, projectCards []string) ([]referenceCard, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,revision,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? ORDER BY id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []referenceCard{}
	for rows.Next() {
		var id, data, media string
		var revision int64
		if err := rows.Scan(&id, &revision, &data, &media); err != nil {
			return nil, err
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(data), &parsed) != nil {
			return nil, fault.New(409, "card_invalid", "原设定卡结构无效，请保留原件后核对")
		}
		var mediaValue any
		if json.Unmarshal([]byte(media), &mediaValue) != nil {
			mediaValue = map[string]any{}
		}
		cards = append(cards, referenceCard{ID: id, Revision: revision, Data: parsed, Media: mediaValue, InList: slices.Contains(projectCards, id)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cards, nil
}

func loadCard(ctx context.Context, tx *sql.Tx, owner, id string, projectCards []string) (json.RawMessage, error) {
	if id == "" || !slices.Contains(projectCards, id) {
		return nil, sql.ErrNoRows
	}
	var revision int64
	var data, media string
	if err := tx.QueryRowContext(ctx, `SELECT revision,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&revision, &data, &media); err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(data), &parsed); err != nil {
		return nil, err
	}
	if parsed["archived"] == true {
		return nil, sql.ErrNoRows
	}
	var mediaValue any
	if json.Unmarshal([]byte(media), &mediaValue) != nil {
		mediaValue = map[string]any{}
	}
	return cardRead(map[string]any{"id": id, "revision": revision, "project_id": nil, "data": parsed, "media_projects": mediaValue})
}
