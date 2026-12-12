package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type ProjectSettings struct{ Projects *Projects }

type SettingCreateInput struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Design string `json:"design"`
}

type SettingUpdateInput struct {
	Title        string  `json:"title"`
	Design       string  `json:"design"`
	Expected     *int64  `json:"expected_revision"`
	Confirmation *string `json:"confirmation"`
}

type SettingAssociationInput struct {
	Expected     *int64  `json:"expected_revision"`
	Action       string  `json:"action"`
	Direction    string  `json:"direction"`
	CardID       *string `json:"card_id"`
	Confirmation *string `json:"confirmation"`
}

type settingRow struct {
	ID, ProjectID, Kind, Title, Design string
	CardID                             sql.NullString
	Revision                           int64
}

func (row settingRow) out() map[string]any {
	var card any
	if row.CardID.Valid {
		card = row.CardID.String
	}
	return map[string]any{"id": row.ID, "project_id": row.ProjectID, "kind": row.Kind, "title": row.Title, "design": row.Design, "card_id": card, "revision": row.Revision}
}

type settingQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s ProjectSettings) loadSetting(ctx context.Context, q settingQuery, owner, projectID, id string) (settingRow, error) {
	var row settingRow
	err := q.QueryRowContext(ctx, `SELECT s.id,s.project_id,s.kind,s.title,s.design,s.card_id,s.revision FROM visual_project_settings s JOIN visual_workshop_projects p ON p.id=s.project_id WHERE s.id=? AND s.project_id=? AND p.owner_user_id=?`, id, projectID, owner).Scan(&row.ID, &row.ProjectID, &row.Kind, &row.Title, &row.Design, &row.CardID, &row.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return row, fault.New(404, "not_found", "项目设定不存在")
	}
	return row, err
}

func settingTitle(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len([]rune(value)) > 120 {
		return "", fault.New(422, "validation_error", "项目设定标题无效")
	}
	return value, nil
}

func normalizeSetting(kind, title string) (string, string, error) {
	kind = strings.TrimSpace(kind)
	if kind != "character" && kind != "scene" && kind != "prop" {
		return "", "", fault.New(422, "validation_error", "项目设定类型无效")
	}
	title, err := settingTitle(title)
	return kind, title, err
}

func (s ProjectSettings) rows(ctx context.Context, q settingQuery, projectID string) ([]settingRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,project_id,kind,title,design,card_id,revision FROM visual_project_settings WHERE project_id=? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []settingRow{}
	for rows.Next() {
		var row settingRow
		if err := rows.Scan(&row.ID, &row.ProjectID, &row.Kind, &row.Title, &row.Design, &row.CardID, &row.Revision); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s ProjectSettings) Create(ctx context.Context, owner, projectID string, input SettingCreateInput) (map[string]any, error) {
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	kind, title, err := normalizeSetting(input.Kind, input.Title)
	if err != nil {
		return nil, err
	}
	row := settingRow{ID: uuid.NewString(), ProjectID: projectID, Kind: kind, Title: title, Design: input.Design}
	err = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_project_settings WHERE project_id=?`, projectID).Scan(&count); err != nil {
			return err
		}
		if count >= 500 {
			return fault.New(409, "visual_setting_limit", "每个项目最多 500 项设定")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,?,?,?,NULL,0)`, row.ID, projectID, kind, title, input.Design)
		return err
	})
	if err != nil {
		return nil, err
	}
	return row.out(), nil
}

type cardRecord struct {
	ID       string
	Revision int64
	Project  sql.NullString
	Data     map[string]any
	Media    map[string]any
}

func (s ProjectSettings) loadCard(ctx context.Context, q settingQuery, owner, id string) (cardRecord, error) {
	var record cardRecord
	var data, media string
	err := q.QueryRowContext(ctx, `SELECT id,revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&record.ID, &record.Revision, &record.Project, &data, &media)
	if errors.Is(err, sql.ErrNoRows) {
		return record, fault.New(404, "not_found", "设定卡不存在")
	}
	if err != nil {
		return record, err
	}
	if json.Unmarshal([]byte(data), &record.Data) != nil || record.Data == nil {
		return record, fault.New(409, "card_invalid", "原设定卡结构无效，请保留原件后核对")
	}
	if json.Unmarshal([]byte(media), &record.Media) != nil || record.Media == nil {
		return record, fault.New(409, "card_invalid", "原设定卡素材归属无效，请保留原件后核对")
	}
	return record, nil
}

func (s ProjectSettings) cardOut(ctx context.Context, q settingQuery, owner, id string) (json.RawMessage, error) {
	record, err := s.loadCard(ctx, q, owner, id)
	if err != nil {
		return nil, err
	}
	var project any
	if record.Project.Valid {
		project = record.Project.String
	}
	return cardRead(map[string]any{"id": record.ID, "revision": record.Revision, "project_id": project, "data": record.Data, "media_projects": record.Media})
}

type impactItem struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	ProjectTitle string `json:"project_title"`
	Title        string `json:"title"`
	Revision     int64  `json:"revision"`
}

func (s ProjectSettings) impact(ctx context.Context, q settingQuery, owner, projectID, settingID, cardID string) (map[string]any, error) {
	var setting *settingRow
	if settingID != "" {
		row, err := s.loadSetting(ctx, q, owner, projectID, settingID)
		if err != nil {
			return nil, err
		}
		setting = &row
	}
	identity := cardID
	if identity == "" && setting != nil && setting.CardID.Valid {
		identity = setting.CardID.String
	}
	var card json.RawMessage
	cardKey := any(nil)
	if identity != "" {
		record, err := s.loadCard(ctx, q, owner, identity)
		if err != nil {
			return nil, err
		}
		card, err = s.cardOut(ctx, q, owner, identity)
		if err != nil {
			return nil, err
		}
		cardKey = []any{record.ID, record.Revision}
	}
	affected := []impactItem{}
	if identity != "" {
		rows, err := q.QueryContext(ctx, `SELECT s.id,s.project_id,p.title,s.title,s.revision FROM visual_project_settings s JOIN visual_workshop_projects p ON p.id=s.project_id WHERE p.owner_user_id=? AND s.card_id=? ORDER BY s.id`, owner, identity)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var item impactItem
			if err := rows.Scan(&item.ID, &item.ProjectID, &item.ProjectTitle, &item.Title, &item.Revision); err != nil {
				rows.Close()
				return nil, err
			}
			affected = append(affected, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if setting != nil && !slices.ContainsFunc(affected, func(item impactItem) bool { return item.ID == setting.ID }) {
		var title string
		if err := q.QueryRowContext(ctx, `SELECT title FROM visual_workshop_projects WHERE owner_user_id=? AND id=?`, owner, setting.ProjectID).Scan(&title); err != nil {
			return nil, err
		}
		affected = append(affected, impactItem{ID: setting.ID, ProjectID: setting.ProjectID, ProjectTitle: title, Title: setting.Title, Revision: setting.Revision})
	}
	sort.Slice(affected, func(i, j int) bool { return affected[i].ID < affected[j].ID })
	var settingOut any
	facts := []any{owner, nil, cardKey, affected}
	if setting != nil {
		settingOut = setting.out()
		facts[1] = settingOut
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	var cardValue any
	if card != nil {
		cardValue = json.RawMessage(card)
	}
	return map[string]any{"confirmation": hex.EncodeToString(sum[:]), "setting": settingOut, "card": cardValue, "affected": affected}, nil
}

func confirmImpact(body map[string]any, token *string) error {
	if token == nil || *token == "" || body["confirmation"] != *token {
		return fault.New(409, "visual_setting_confirmation", "关联内容或影响范围已变化，请重新确认覆盖")
	}
	return nil
}

// synchronize pushes one card's text to every owner setting that references it.
func (s ProjectSettings) synchronize(ctx context.Context, tx *sql.Tx, owner string, card cardRecord) (map[string]map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,project_id,title,design,revision FROM visual_project_settings WHERE project_id IN (SELECT id FROM visual_workshop_projects WHERE owner_user_id=?) AND card_id=?`, owner, card.ID)
	if err != nil {
		return nil, err
	}
	type target struct {
		ID, ProjectID, Title, Design string
		Revision                     int64
	}
	targets := []target{}
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.Title, &item.Design, &item.Revision); err != nil {
			rows.Close()
			return nil, err
		}
		targets = append(targets, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	title, _ := card.Data["title"].(string)
	design, _ := card.Data["design"].(string)
	changed := map[string]map[string]bool{}
	for _, item := range targets {
		if item.Title == title && item.Design == design {
			continue
		}
		result, err := tx.ExecContext(ctx, `UPDATE visual_project_settings SET title=?,design=?,revision=revision+1 WHERE id=? AND project_id=? AND card_id=? AND revision=?`, title, design, item.ID, item.ProjectID, card.ID, item.Revision)
		if err != nil {
			return nil, err
		}
		if n, e := result.RowsAffected(); e != nil {
			return nil, e
		} else if n != 1 {
			return nil, fault.New(409, "visual_setting_confirmation", "关联设定已变化，请重新确认")
		}
		saved, err := s.loadSetting(ctx, tx, owner, item.ProjectID, item.ID)
		if err != nil {
			return nil, err
		}
		if saved.Title != title || saved.Design != design || saved.Revision != item.Revision+1 || saved.CardID.String != card.ID {
			return nil, fault.New(503, "card_sync_unconfirmed", "关联设定同步与回读不一致")
		}
		if changed[item.ProjectID] == nil {
			changed[item.ProjectID] = map[string]bool{}
		}
		changed[item.ProjectID][item.ID] = true
	}
	return changed, nil
}

func (s ProjectSettings) rewriteScripts(ctx context.Context, tx *sql.Tx, projectID string, changed map[string]bool) error {
	if len(changed) == 0 {
		return nil
	}
	stored, revision, err := scriptRow(ctx, tx, projectID)
	if err != nil || stored == nil {
		return err
	}
	settings, err := settingRefs(ctx, tx, projectID)
	if err != nil {
		return err
	}
	episodes, used, err := project.RewriteScriptSettings(stored, settings, changed)
	if err != nil {
		return err
	}
	if !used {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE visual_scripts SET episodes=?,revision=? WHERE project_id=? AND revision=?`, string(episodes), revision+1, projectID, revision)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != 1 {
		return fault.New(409, "visual_script_conflict", "剧本已变化，请重新读取")
	}
	saved, rev, err := scriptRow(ctx, tx, projectID)
	if err != nil {
		return err
	}
	if string(saved) != string(episodes) || rev != revision+1 {
		return fault.New(503, "card_sync_unconfirmed", "关联剧本同步与回读不一致")
	}
	return nil
}

func (s ProjectSettings) rewriteMany(ctx context.Context, tx *sql.Tx, changed map[string]map[string]bool) error {
	for projectID, ids := range changed {
		if err := s.rewriteScripts(ctx, tx, projectID, ids); err != nil {
			return err
		}
	}
	return nil
}

func (s ProjectSettings) Update(ctx context.Context, owner, projectID, settingID string, input SettingUpdateInput) (map[string]any, error) {
	if input.Expected == nil || *input.Expected < 0 {
		return nil, fault.New(422, "validation_error", "需要项目设定修订号")
	}
	title, err := settingTitle(input.Title)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		row, err := s.loadSetting(ctx, tx, owner, projectID, settingID)
		if err != nil {
			return err
		}
		if row.Revision != *input.Expected {
			return fault.New(409, "visual_setting_conflict", "项目设定已更新，请保留草稿并重新核对")
		}
		changed := row.Title != title || row.Design != input.Design
		switch {
		case changed && row.CardID.Valid:
			impact, err := s.impact(ctx, tx, owner, projectID, settingID, "")
			if err != nil {
				return err
			}
			if err := confirmImpact(impact, input.Confirmation); err != nil {
				return err
			}
			card, err := s.loadCard(ctx, tx, owner, row.CardID.String)
			if err != nil {
				return err
			}
			if archived, _ := card.Data["archived"].(bool); archived {
				return fault.New(409, "visual_setting_archived", "关联卡已归档，请先解除关联")
			}
			card.Data["title"] = title
			card.Data["design"] = input.Design
			data, _ := json.Marshal(card.Data)
			if _, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,revision=revision+1 WHERE owner_user_id=? AND id=?`, string(data), owner, card.ID); err != nil {
				return err
			}
			changedIDs, err := s.synchronize(ctx, tx, owner, card)
			if err != nil {
				return err
			}
			if err := s.rewriteMany(ctx, tx, changedIDs); err != nil {
				return err
			}
		case changed:
			if _, err := tx.ExecContext(ctx, `UPDATE visual_project_settings SET title=?,design=?,revision=revision+1 WHERE id=?`, title, input.Design, row.ID); err != nil {
				return err
			}
			if err := s.rewriteScripts(ctx, tx, projectID, map[string]bool{row.ID: true}); err != nil {
				return err
			}
		}
		row, err = s.loadSetting(ctx, tx, owner, projectID, settingID)
		if err != nil {
			return err
		}
		out = row.out()
		return nil
	})
	return out, err
}

func (s ProjectSettings) Associate(ctx context.Context, owner, projectID, settingID string, input SettingAssociationInput) (map[string]any, error) {
	if input.Expected == nil || *input.Expected < 0 || (input.Action != "link" && input.Action != "create" && input.Action != "unlink") {
		return nil, fault.New(422, "validation_error", "设定关联请求无效")
	}
	var out map[string]any
	err := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		row, err := s.loadSetting(ctx, tx, owner, projectID, settingID)
		if err != nil {
			return err
		}
		if row.Revision != *input.Expected {
			return fault.New(409, "visual_setting_conflict", "项目设定已更新，请保留草稿并重新核对")
		}
		var card cardRecord
		if input.Action == "unlink" {
			if _, err := tx.ExecContext(ctx, `UPDATE visual_project_settings SET card_id=NULL,revision=revision+1 WHERE id=?`, row.ID); err != nil {
				return err
			}
			if err := s.rewriteScripts(ctx, tx, projectID, map[string]bool{row.ID: true}); err != nil {
				return err
			}
		} else {
			switch input.Action {
			case "create":
				var count int
				if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_asset_cards WHERE owner_user_id=?`, owner).Scan(&count); err != nil {
					return err
				}
				if count >= 500 {
					return fault.New(409, "visual_card_limit", "设定库最多 500 张卡")
				}
				card = cardRecord{ID: uuid.NewString(), Data: map[string]any{"kind": row.Kind, "title": row.Title, "design": row.Design, "archived": false, "candidate_task_ids": []any{}, "candidate_asset_ids": []any{}}, Media: map[string]any{}}
				data, _ := json.Marshal(card.Data)
				if _, err := tx.ExecContext(ctx, `INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,?,NULL,0,?,'{}')`, card.ID, owner, string(data)); err != nil {
					return err
				}
			case "link":
				if input.CardID == nil || *input.CardID == "" {
					return fault.New(422, "visual_setting_card", "请选择设定卡")
				}
				impact, err := s.impact(ctx, tx, owner, projectID, settingID, *input.CardID)
				if err != nil {
					return err
				}
				if err := confirmImpact(impact, input.Confirmation); err != nil {
					return err
				}
				card, err = s.loadCard(ctx, tx, owner, *input.CardID)
				if err != nil {
					return err
				}
				kind, _ := card.Data["kind"].(string)
				archived, _ := card.Data["archived"].(bool)
				if kind != row.Kind || archived {
					return fault.New(422, "visual_setting_card", "请选择未归档的同类型设定卡")
				}
				if input.Direction == "setting_to_card" {
					card.Data["title"] = row.Title
					card.Data["design"] = row.Design
					data, _ := json.Marshal(card.Data)
					if _, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,revision=revision+1 WHERE owner_user_id=? AND id=?`, string(data), owner, card.ID); err != nil {
						return err
					}
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE visual_project_settings SET card_id=?,revision=revision+1 WHERE id=?`, card.ID, row.ID); err != nil {
				return err
			}
			var raw string
			if err := tx.QueryRowContext(ctx, `SELECT project_card_ids FROM visual_canvas_documents WHERE project_id=?`, projectID).Scan(&raw); err != nil {
				return err
			}
			var ids []string
			if json.Unmarshal([]byte(raw), &ids) != nil {
				return fault.New(409, "canvas_invalid", "原画布设定卡列表无效")
			}
			if !slices.Contains(ids, card.ID) {
				ids = append(ids, card.ID)
				encoded, _ := json.Marshal(ids)
				if _, err := tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET project_card_ids=?,revision=revision+1,updated_at=? WHERE project_id=?`, string(encoded), stamp(), projectID); err != nil {
					return err
				}
			}
			changedIDs, err := s.synchronize(ctx, tx, owner, card)
			if err != nil {
				return err
			}
			if changedIDs[projectID] == nil {
				changedIDs[projectID] = map[string]bool{}
			}
			changedIDs[projectID][row.ID] = true
			if err := s.rewriteMany(ctx, tx, changedIDs); err != nil {
				return err
			}
		}
		row, err = s.loadSetting(ctx, tx, owner, projectID, settingID)
		if err != nil {
			return err
		}
		out = map[string]any{"setting": row.out(), "card": nil}
		if row.CardID.Valid {
			value, err := s.cardOut(ctx, tx, owner, row.CardID.String)
			if err != nil {
				return err
			}
			out["card"] = json.RawMessage(value)
		}
		return nil
	})
	return out, err
}

func (s ProjectSettings) Impact(ctx context.Context, owner, projectID, settingID, cardID string) (map[string]any, error) {
	return s.impact(ctx, s.Projects.db, owner, projectID, settingID, cardID)
}

func (s ProjectSettings) CardImpact(ctx context.Context, owner, cardID string) (map[string]any, error) {
	return s.impact(ctx, s.Projects.db, owner, "", "", cardID)
}
