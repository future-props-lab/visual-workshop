package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func scriptRow(ctx context.Context, q query, projectID string) (json.RawMessage, int64, error) {
	var raw string
	var revision int64
	err := q.QueryRowContext(ctx, `SELECT episodes,revision FROM visual_scripts WHERE project_id=?`, projectID).Scan(&raw, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return json.RawMessage(raw), revision, nil
}

func settingRefs(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, projectID string) (map[string]project.SettingRef, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,kind,title,card_id FROM visual_project_settings WHERE project_id=?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]project.SettingRef{}
	for rows.Next() {
		var id, kind, title string
		var card sql.NullString
		if err := rows.Scan(&id, &kind, &title, &card); err != nil {
			return nil, err
		}
		value := project.SettingRef{Kind: kind, Title: title}
		if card.Valid {
			v := card.String
			value.CardID = &v
		}
		out[id] = value
	}
	return out, rows.Err()
}

func projectCardIDs(ctx context.Context, q query, projectID string) (map[string]bool, error) {
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT project_card_ids FROM visual_canvas_documents WHERE project_id=?`, projectID).Scan(&raw); err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fault.New(409, "canvas_invalid", "原画布设定卡列表无效")
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// validateScriptCards accepts only newly introduced account-card references that
// belong to the project workbench and still match their declared kind.
func validateScriptCards(ctx context.Context, tx *sql.Tx, owner, projectID string, stored, next json.RawMessage) error {
	previous := map[project.ScriptCardReference]bool{}
	for _, ref := range project.ScriptCards(stored) {
		previous[ref] = true
	}
	cards, err := projectCardIDs(ctx, tx, projectID)
	if err != nil {
		return err
	}
	checked := map[string]bool{}
	for _, ref := range project.ScriptCards(next) {
		if previous[ref] || checked[ref.ID] {
			continue
		}
		checked[ref.ID] = true
		if !cards[ref.ID] {
			return fault.New(422, "visual_script_reference", "素材不存在、类型不符或未加入当前项目")
		}
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, ref.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(422, "visual_script_reference", "素材不存在、类型不符或未加入当前项目")
		}
		if err != nil {
			return err
		}
		var data struct {
			Kind     string `json:"kind"`
			Archived bool   `json:"archived"`
		}
		if json.Unmarshal([]byte(raw), &data) != nil || data.Kind != ref.Kind || data.Archived {
			return fault.New(422, "visual_script_reference", "素材不存在、类型不符或未加入当前项目")
		}
	}
	return nil
}

type ScriptWriter struct{ Projects *Projects }

func (s ScriptWriter) UpdateScript(ctx context.Context, owner, projectID string, input project.ScriptUpdateInput) (json.RawMessage, error) {
	if input.Expected == nil || *input.Expected < 0 {
		return nil, fault.New(422, "validation_error", "需要剧本修订号")
	}
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	expected := int64(*input.Expected)
	err := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		stored, current, err := scriptRow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if current != expected {
			return fault.New(409, "visual_script_conflict", "剧本已在其他窗口更新")
		}
		settings, err := settingRefs(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if err := project.ValidateScriptSettings(input.Episodes, settings); err != nil {
			return err
		}
		if err := validateScriptCards(ctx, tx, owner, projectID, stored, input.Episodes); err != nil {
			return err
		}
		episodes, err := project.NormalizeScript(input.Episodes, settings)
		if err != nil {
			return err
		}
		revision := current + 1
		if stored == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,?)`, projectID, string(episodes), revision)
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE visual_scripts SET episodes=?,revision=? WHERE project_id=?`, string(episodes), revision, projectID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.Projects.Script(ctx, owner, projectID)
}
