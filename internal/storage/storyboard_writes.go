package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf16"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func loadStoryboard(ctx context.Context, q query, owner, id string) ([]project.StoryboardShot, int64, error) {
	if _, err := load(ctx, q, owner, id); err != nil {
		return nil, 0, err
	}
	var raw string
	var revision int64
	err := q.QueryRowContext(ctx, `SELECT shots,revision FROM visual_storyboards WHERE project_id=?`, id).Scan(&raw, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return []project.StoryboardShot{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var shots []project.StoryboardShot
	if err = json.Unmarshal([]byte(raw), &shots); err != nil {
		return nil, 0, err
	}
	return shots, revision, nil
}
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func validateScriptReference(ctx context.Context, q query, id string, src *project.ScriptReference) error {
	var raw string
	var revision int64
	err := q.QueryRowContext(ctx, `SELECT episodes,revision FROM visual_scripts WHERE project_id=?`, id).Scan(&raw, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(409, "visual_script_conflict", "来源剧本不存在或已变化")
	}
	if err != nil {
		return err
	}
	if revision != src.Revision {
		return fault.New(409, "visual_script_conflict", "来源剧本已经变化，请重新读取")
	}
	var episodes []any
	if json.Unmarshal([]byte(raw), &episodes) != nil {
		return fault.New(409, "script_invalid", "来源剧本结构无效")
	}
	if err = project.ScriptProjection(episodes); err != nil {
		return err
	}
	for _, ev := range episodes {
		ep, _ := ev.(map[string]any)
		scenes, _ := ep["scenes"].([]any)
		for _, sv := range scenes {
			scene, _ := sv.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, value := range shots {
				shot, _ := value.(map[string]any)
				if shot["id"] != src.SceneID {
					continue
				}
				if src.Excerpt != "" {
					text, _ := shot["text"].(string)
					units := utf16.Encode([]rune(text))
					if src.Start == nil || src.End == nil || *src.Start < 0 || *src.End > len(units) || string(utf16.Decode(units[*src.Start:*src.End])) != src.Excerpt {
						return fault.New(422, "visual_storyboard_source", "剧本选区与当前版本不符")
					}
				}
				return nil
			}
		}
	}
	return fault.New(409, "visual_script_conflict", "来源剧本镜头不存在")
}
func validatePrevisReference(ctx context.Context, q query, projectID string, raw json.RawMessage) error {
	var p struct {
		Scene     string                     `json:"scene_id"`
		Revision  int64                      `json:"stage_revision"`
		Camera    *string                    `json:"camera_id"`
		Overrides map[string]json.RawMessage `json:"overrides"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var revision int64
	var document string
	err := q.QueryRowContext(ctx, `SELECT revision,document FROM visual_previs_scenes WHERE project_id=? AND id=?`, projectID, p.Scene).Scan(&revision, &document)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(422, "visual_storyboard_reference", "预演场景不属于当前项目")
	}
	if err != nil {
		return err
	}
	if p.Revision != revision {
		return fault.New(409, "visual_previs_stage_conflict", "共享舞台已更新，请重新核对")
	}
	var stage map[string]json.RawMessage
	if err = json.Unmarshal([]byte(document), &stage); err != nil {
		return err
	}
	ids := func(raw json.RawMessage) map[string]bool {
		var items []struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &items)
		out := map[string]bool{}
		for _, v := range items {
			out[v.ID] = true
		}
		return out
	}
	if p.Camera != nil && !ids(stage["cameras"])[*p.Camera] && !ids(p.Overrides["cameras"])[*p.Camera] {
		return fault.New(422, "visual_storyboard_reference", "预演机位不存在")
	}
	objects := ids(stage["objects"])
	for id := range ids(p.Overrides["objects"]) {
		if !objects[id] {
			return fault.New(422, "visual_storyboard_reference", "镜头覆盖引用的舞台对象不存在")
		}
	}
	return nil
}

func (s *Projects) PutStoryboard(ctx context.Context, owner, id string, input project.StoryboardInput, fresh func(context.Context) error) (json.RawMessage, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		previous, revision, err := loadStoryboard(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if revision != int64(input.Expected) {
			return fault.New(409, "visual_storyboard_conflict", "分镜已在其他窗口更新，请保留草稿并重新读取")
		}
		if err = canvasAdmission(ctx, tx, owner, id); err != nil {
			return err
		}
		canvas, err := loadCanvas(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		var nodes []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		}
		if err = json.Unmarshal(canvas.Nodes, &nodes); err != nil {
			return err
		}
		kinds := map[string]string{}
		for _, node := range nodes {
			kinds[node.ID] = node.Kind
		}
		prior := map[string]project.StoryboardShot{}
		for _, shot := range previous {
			prior[shot.ID] = shot
		}
		for _, shot := range input.Shots {
			old, exists := prior[shot.ID]
			for _, ref := range []struct {
				New, Old *string
				Kind     string
			}{{shot.ImageNode, old.ImageNode, "image"}, {shot.VideoNode, old.VideoNode, "video"}, {shot.OriginNode, old.OriginNode, "origin"}} {
				if ref.New == nil || exists && stringValue(ref.New) == stringValue(ref.Old) {
					continue
				}
				kind := kinds[*ref.New]
				if kind != ref.Kind && (ref.Kind != "origin" || kind != "image" && kind != "video") {
					return fault.New(422, "visual_storyboard_reference", "分镜节点不属于当前项目或类型不符")
				}
			}
			for _, cardID := range shot.CardIDs {
				if exists && slices.Contains(old.CardIDs, cardID) {
					continue
				}
				if !slices.Contains(canvas.Cards, cardID) {
					return fault.New(422, "visual_storyboard_reference", "请先将设定卡加入当前项目")
				}
				var found bool
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_asset_cards WHERE owner_user_id=? AND id=?)`, owner, cardID).Scan(&found); err != nil {
					return err
				}
				if !found {
					return fault.New(422, "visual_storyboard_reference", "设定卡不属于当前账号")
				}
			}
			if shot.Source != nil && (!exists || !sameJSON(old.Source, shot.Source)) {
				if err = validateScriptReference(ctx, tx, id, shot.Source); err != nil {
					return err
				}
			}
			if len(shot.Previs) > 0 && string(shot.Previs) != "null" && (!exists || !sameJSON(old.Previs, shot.Previs)) {
				if err = validatePrevisReference(ctx, tx, id, shot.Previs); err != nil {
					return err
				}
			}
		}
		raw, err := json.Marshal(input.Shots)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO visual_storyboards(project_id,shots,revision) VALUES(?,?,?) ON CONFLICT(project_id) DO UPDATE SET shots=excluded.shots,revision=excluded.revision`, id, string(raw), revision+1); err != nil {
			return err
		}
		result, err = contracts.Read("StoryboardOut", map[string]any{"revision": revision + 1, "shots": input.Shots})
		if err != nil {
			return err
		}
		stored, actual, err := loadStoryboard(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if actual != revision+1 || !sameJSON(stored, input.Shots) {
			return fault.New(503, "storyboard_write_unconfirmed", "分镜写入与回读不一致")
		}
		return nil
	})
	return result, err
}
