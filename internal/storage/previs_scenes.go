package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

const modelMIME = "model/gltf-binary"

type PrevisAssetSource interface {
	Describe(context.Context, string, string) (assets.Asset, error)
}

type PrevisScenes struct {
	Projects *Projects
	Assets   PrevisAssetSource
}

type PrevisSceneInput struct {
	Title         string          `json:"title"`
	FormatVersion *int            `json:"format_version"`
	Document      json.RawMessage `json:"document"`
	ScriptSource  json.RawMessage `json:"script_source"`
	Expected      *int64          `json:"expected_revision"`
}

func (input PrevisSceneInput) validated() (PrevisSceneInput, []string, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 120 {
		return PrevisSceneInput{}, nil, fault.New(422, "validation_error", "预演场景标题无效")
	}
	if input.FormatVersion == nil || *input.FormatVersion != 1 {
		return PrevisSceneInput{}, nil, fault.New(422, "validation_error", "预演场景格式版本无效")
	}
	if err := project.ValidatePrevisDocument(input.Document); err != nil {
		return PrevisSceneInput{}, nil, err
	}
	models := project.SceneAssets(input.Document)
	if len(models) > 500 {
		return PrevisSceneInput{}, nil, fault.New(422, "visual_asset_scope_limit", "关联素材数量超过限制")
	}
	var source json.RawMessage
	raw := bytes.TrimSpace(input.ScriptSource)
	if len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		var value struct {
			SceneID  string `json:"scene_id"`
			Revision *int64 `json:"revision"`
		}
		if json.Unmarshal(raw, &value) != nil || value.SceneID == "" || value.Revision == nil || *value.Revision < 0 {
			return PrevisSceneInput{}, nil, fault.New(422, "validation_error", "预演场景剧本来源无效")
		}
		source = json.RawMessage(raw)
	}
	input.Title, input.ScriptSource = title, source
	return input, models, nil
}

func (s PrevisScenes) validate(ctx context.Context, owner, projectID string, input PrevisSceneInput) (string, json.RawMessage, error) {
	input, models, err := input.validated()
	if err != nil {
		return "", nil, err
	}
	if s.Assets == nil {
		return "", nil, fault.New(503, "visual_asset_scope_unavailable", "项目素材校验未配置")
	}
	for _, id := range models {
		asset, err := s.Assets.Describe(ctx, owner, id)
		if err != nil || !asset.ProjectID.Valid || asset.ProjectID.String != projectID || asset.MIMEType != modelMIME {
			if err == nil {
				err = fault.New(422, "visual_asset_scope", "素材已删除、类型不符或不属于当前项目")
			}
			return "", nil, err
		}
	}
	return input.Title, input.ScriptSource, nil
}

func (s PrevisScenes) checkSource(ctx context.Context, projectID string, source json.RawMessage) error {
	raw := bytes.TrimSpace(source)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var value struct {
		SceneID  string `json:"scene_id"`
		Revision int64  `json:"revision"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return fault.New(422, "validation_error", "预演场景剧本来源无效")
	}
	stored, revision, err := scriptRow(ctx, s.Projects.db, projectID)
	if err != nil {
		return err
	}
	found := false
	for _, id := range project.ScriptShotIDs(stored) {
		if id == value.SceneID {
			found = true
			break
		}
	}
	if revision != value.Revision || !found {
		return fault.New(409, "visual_script_conflict", "来源剧本已经变化，请重新读取")
	}
	return nil
}

func previsConflict(current json.RawMessage) error {
	return &fault.Error{Status: 409, Code: "previs_revision_conflict", Detail: "预演场景已在其他窗口更新", Current: current}
}

func (s PrevisScenes) Create(ctx context.Context, owner, projectID string, input PrevisSceneInput) (json.RawMessage, error) {
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	title, source, err := s.validate(ctx, owner, projectID, input)
	if err != nil {
		return nil, err
	}
	if err := s.checkSource(ctx, projectID, source); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	now := stamp()
	err = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_previs_scenes WHERE project_id=?`, projectID).Scan(&count); err != nil {
			return err
		}
		if count >= 100 {
			return fault.New(409, "previs_scene_limit", "项目最多可创建 100 个预演场景")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at,script_source) VALUES(?,?,?,?,?,0,?,?,?)`, id, projectID, title, 1, string(input.Document), now, now, nullableJSON(source))
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.Projects.PrevisScene(ctx, owner, projectID, id)
}

func nullableJSON(raw json.RawMessage) any {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return nil
	}
	return string(value)
}

func (s PrevisScenes) Update(ctx context.Context, owner, projectID, sceneID string, input PrevisSceneInput) (json.RawMessage, error) {
	if input.Expected == nil || *input.Expected < 0 {
		return nil, fault.New(422, "validation_error", "需要预演场景修订号")
	}
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	title, source, err := s.validate(ctx, owner, projectID, input)
	if err != nil {
		return nil, err
	}
	expected := *input.Expected
	err = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var revision int64
		err := tx.QueryRowContext(ctx, `SELECT revision FROM visual_previs_scenes WHERE project_id=? AND id=?`, projectID, sceneID).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(404, "not_found", "预演场景不存在")
		}
		if err != nil {
			return err
		}
		if revision != expected {
			return errPrevisConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE visual_previs_scenes SET title=?,format_version=1,document=?,script_source=?,revision=?,updated_at=? WHERE project_id=? AND id=? AND revision=?`, title, string(input.Document), nullableJSON(source), revision+1, stamp(), projectID, sceneID, revision)
		return err
	})
	if errors.Is(err, errPrevisConflict) {
		current, loadErr := s.Projects.PrevisScene(ctx, owner, projectID, sceneID)
		if loadErr != nil {
			return nil, loadErr
		}
		return nil, previsConflict(current)
	}
	if err != nil {
		return nil, err
	}
	return s.Projects.PrevisScene(ctx, owner, projectID, sceneID)
}

var errPrevisConflict = errors.New("previs revision conflict")

func (s PrevisScenes) Delete(ctx context.Context, owner, projectID, sceneID string, expected int64) (map[string]any, error) {
	if expected < 0 {
		return nil, fault.New(422, "validation_error", "需要预演场景修订号")
	}
	if _, err := s.Projects.Get(ctx, owner, projectID); err != nil {
		return nil, err
	}
	err := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var revision int64
		err := tx.QueryRowContext(ctx, `SELECT revision FROM visual_previs_scenes WHERE project_id=? AND id=?`, projectID, sceneID).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(404, "not_found", "预演场景不存在")
		}
		if err != nil {
			return err
		}
		if revision != expected {
			return errPrevisConflict
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM visual_previs_scenes WHERE project_id=? AND id=? AND revision=?`, projectID, sceneID, revision)
		return err
	})
	if errors.Is(err, errPrevisConflict) {
		current, loadErr := s.Projects.PrevisScene(ctx, owner, projectID, sceneID)
		if loadErr != nil {
			return nil, loadErr
		}
		return nil, previsConflict(current)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}
