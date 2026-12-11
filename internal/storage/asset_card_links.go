package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// AssetCardLinks mirrors the provider's explicit reverse associations only.
// Equal names, prompts, missing cards or foreign canvases never imply a link.
func (s *Projects) AssetCardLinks(ctx context.Context, owner string, ids []string) (project.AssetCardLinks, error) {
	out := project.AssetCardLinks{Items: []project.AssetCardLink{}}
	if len(ids) < 1 || len(ids) > 500 {
		return out, fault.New(422, "validation_error", "需要1至500个素材编号")
	}
	wanted := map[string]map[string]bool{}
	for _, id := range ids {
		wanted[id] = map[string]bool{}
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, `SELECT id,data FROM visual_asset_cards WHERE owner_user_id=?`, owner)
	if e != nil {
		return out, e
	}
	known := map[string]bool{}
	for rows.Next() {
		var id, raw string
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return out, e
		}
		var data map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &data) != nil || data == nil {
			rows.Close()
			return out, fault.New(409, "card_invalid", "原设定卡结构无效；没有推测素材关联")
		}
		known[id] = true
		var asset string
		_ = json.Unmarshal(data["adopted_asset_id"], &asset)
		if set, ok := wanted[asset]; ok {
			set[id] = true
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	rows, e = tx.QueryContext(ctx, `SELECT c.nodes FROM visual_canvas_documents c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=?`, owner)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var raw string
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return out, e
		}
		var nodes []struct {
			Asset string `json:"asset_id"`
			Card  string `json:"design_card_id"`
			Draft *struct {
				References []struct {
					Asset string `json:"asset_id"`
					Card  string `json:"card_id"`
				} `json:"design_references"`
			} `json:"generation_draft"`
		}
		if json.Unmarshal([]byte(raw), &nodes) != nil || nodes == nil {
			rows.Close()
			return out, fault.New(409, "invalid_canvas", "原画布关联结构不可读")
		}
		add := func(asset, card string) {
			if set, ok := wanted[asset]; ok && known[card] {
				set[card] = true
			}
		}
		for _, node := range nodes {
			add(node.Asset, node.Card)
			if node.Draft != nil {
				for _, ref := range node.Draft.References {
					add(ref.Asset, ref.Card)
				}
			}
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	keys := make([]string, 0, len(wanted))
	for key := range wanted {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, asset := range keys {
		cards := []string{}
		for card := range wanted[asset] {
			cards = append(cards, card)
		}
		slices.Sort(cards)
		out.Items = append(out.Items, project.AssetCardLink{AssetID: asset, CardIDs: cards})
	}
	return out, ctx.Err()
}
