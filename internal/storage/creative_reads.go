package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"slices"
)

func (s *Projects) Script(ctx context.Context, owner, id string) (json.RawMessage, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	var raw string
	var revision int64
	err := s.db.QueryRowContext(ctx, "SELECT episodes,revision FROM visual_scripts WHERE project_id=?", id).Scan(&raw, &revision)
	episodes := []any{}
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &episodes); err != nil {
			return nil, err
		}
	}
	if err := project.ScriptProjection(episodes); err != nil {
		return nil, err
	}
	return contracts.Read("ScriptOut", map[string]any{"episodes": episodes, "revision": revision})
}
func (s *Projects) Storyboard(ctx context.Context, owner, id string) (json.RawMessage, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	var raw string
	var revision int64
	err := s.db.QueryRowContext(ctx, "SELECT shots,revision FROM visual_storyboards WHERE project_id=?", id).Scan(&raw, &revision)
	shots := []any{}
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &shots); err != nil {
			return nil, err
		}
	}
	return contracts.Read("StoryboardOut", map[string]any{"shots": shots, "revision": revision})
}
func (s *Projects) Settings(ctx context.Context, owner, id string) ([]json.RawMessage, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	rows, err := s.rowsJSON(ctx, "SELECT id,project_id,kind,title,design,card_id,revision FROM visual_project_settings WHERE project_id=? ORDER BY id", nil, id)
	if err != nil {
		return nil, err
	}
	out := []json.RawMessage{}
	for _, row := range rows {
		row["title"] = textutil.Trim(text(row["title"]))
		raw, err := contracts.Read("ProjectSettingOut", row)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}
func (s *Projects) Cards(ctx context.Context, owner, id string) ([]json.RawMessage, error) {
	var selected []string
	if id != "" {
		canvas, err := s.Canvas(ctx, owner, id)
		if err != nil {
			return nil, err
		}
		selected = canvas.Cards
	}
	rows, err := s.rowsJSON(ctx, "SELECT id,revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? ORDER BY id", map[string]bool{"data": true, "media_projects": true}, owner)
	if err != nil {
		return nil, err
	}
	out := []json.RawMessage{}
	for _, row := range rows {
		if id != "" && !slices.Contains(selected, text(row["id"])) {
			continue
		}
		raw, err := cardRead(row)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

func cardRead(row map[string]any) (json.RawMessage, error) {
	data, ok := row["data"].(map[string]any)
	if !ok {
		return nil, fault.New(409, "card_invalid", "原设定卡结构无效，请保留原件后核对")
	}
	delete(data, "facts")
	delete(data, "proposed_design")
	data["id"] = row["id"]
	data["revision"] = row["revision"]
	data["source_project_id"] = row["project_id"]
	data["media_projects"] = row["media_projects"]
	if data["media_projects"] == nil {
		data["media_projects"] = map[string]any{}
	}
	data["title"] = textutil.Trim(text(data["title"]))
	if data["voice_asset_id"] != nil && data["kind"] != "character" {
		return nil, fault.New(422, "card_invalid", "只有角色卡可以绑定角色语音")
	}
	raw, err := contracts.Read("CardOut", data)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
