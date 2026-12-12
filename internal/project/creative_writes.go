package project

import (
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/google/uuid"
)

type ScriptReference struct {
	SceneID  string `json:"scene_id"`
	Revision int64  `json:"revision"`
	Excerpt  string `json:"excerpt,omitempty"`
	Start    *int   `json:"start,omitempty"`
	End      *int   `json:"end,omitempty"`
}
type CardData struct {
	InheritVoice    bool             `json:"-"`
	Kind            string           `json:"kind"`
	Title           string           `json:"title"`
	Design          string           `json:"design"`
	Voice           *string          `json:"voice_asset_id"`
	Source          *ScriptReference `json:"source"`
	Parent          *string          `json:"parent_id"`
	ParentAsset     *string          `json:"parent_asset_id"`
	CandidateTasks  []string         `json:"candidate_task_ids"`
	CandidateAssets []string         `json:"candidate_asset_ids"`
	Adopted         *string          `json:"adopted_asset_id"`
	Model           *string          `json:"model_asset_key"`
	Archived        bool             `json:"archived"`
}

// CardImageUpdate keeps card identity/lineage stable. It updates descriptive
// fields and image candidates without propagating into immutable shot inputs.
type CardImageUpdate struct {
	Confirmation *string
	Expected     jsonio.Integer64
	Data         CardData
}

type CardArchiveInput struct {
	Expected map[string]jsonio.Integer64 `json:"expected_revisions"`
	Archived bool                        `json:"archived"`
}

func DecodeCardArchive(raw json.RawMessage) (CardArchiveInput, error) {
	var out CardArchiveInput
	var fields map[string]json.RawMessage
	bad := func() (CardArchiveInput, error) {
		return out, fault.New(422, "validation_error", "需要归档状态与1至500张卡片的非负版本")
	}
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 2 || len(fields["archived"]) == 0 || string(fields["archived"]) == "null" || json.Unmarshal(raw, &out) != nil || len(out.Expected) < 1 || len(out.Expected) > 500 {
		return bad()
	}
	for id, rev := range out.Expected {
		if _, err := uuid.Parse(id); err != nil || rev < 0 {
			return bad()
		}
	}
	return out, nil
}

func DecodeCardImageUpdate(raw json.RawMessage) (CardImageUpdate, error) {
	return decodeCardUpdate(raw, false)
}

func DecodeLibraryCardUpdate(raw json.RawMessage) (CardImageUpdate, error) {
	return decodeCardUpdate(raw, true)
}

func decodeCardUpdate(raw json.RawMessage, library bool) (CardImageUpdate, error) {
	var fields map[string]json.RawMessage
	var out CardImageUpdate
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return out, fault.New(422, "validation_error", "需要设定卡对象")
	}
	if len(fields["expected_revision"]) == 0 || json.Unmarshal(fields["expected_revision"], &out.Expected) != nil || out.Expected < 0 {
		return out, fault.New(422, "validation_error", "需要非负设定卡版本")
	}
	delete(fields, "expected_revision")
	if sync := fields["sync_confirmation"]; len(sync) > 0 && string(sync) != "null" && string(sync) != `""` {
		if !library {
			return out, fault.New(422, "visual_card_sync_unavailable", "此接口不自动覆盖其他文档，请显式更新当前引用")
		}
		if json.Unmarshal(sync, &out.Confirmation) != nil {
			return out, fault.New(422, "validation_error", "设定同步确认无效")
		}
	}
	delete(fields, "sync_confirmation")
	data, _ := json.Marshal(fields)
	var err error
	out.Data, err = decodeCardData(data, library, false)
	return out, err
}

// Reuse the frozen public schema, including its UUID, size and extra-field rules.
// Server-owned fields are never accepted as creation input.
func DecodeCardData(raw json.RawMessage) (CardData, error) {
	return decodeCardData(raw, false, false)
}

func DecodeLibraryCard(raw json.RawMessage) (CardData, error) {
	return decodeCardData(raw, false, true)
}

func decodeCardData(raw json.RawMessage, keepTasks, inheritVoice bool) (CardData, error) {
	var fields map[string]json.RawMessage
	var out CardData
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return out, fault.New(422, "validation_error", "需要设定卡对象")
	}
	for key := range fields {
		if slices.Contains([]string{"id", "revision", "media_projects", "source_project_id"}, key) {
			return out, fault.New(422, "validation_error", "不能指定服务端设定卡字段")
		}
	}
	fields["id"] = json.RawMessage(`"00000000-0000-0000-0000-000000000000"`)
	fields["revision"] = json.RawMessage(`0`)
	normalized, err := contracts.Read("CardOut", fields)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(normalized, &out); err != nil {
		return out, err
	}
	out.Title = textutil.Trim(out.Title)
	if out.Title == "" {
		return out, fault.New(422, "validation_error", "设定卡名称不能为空")
	}
	if out.Voice != nil && out.Kind != "character" {
		return out, fault.New(422, "visual_card_reference", "只有角色卡可以绑定角色语音")
	}
	if !keepTasks && len(out.CandidateTasks) > 0 {
		return out, fault.New(422, "visual_card_reference", "候选任务须通过设定卡生成")
	}
	if out.ParentAsset != nil && out.Parent == nil {
		return out, fault.New(422, "visual_card_parent", "父图需要关联父卡")
	}
	unique := make([]string, 0, len(out.CandidateAssets))
	for _, id := range out.CandidateAssets {
		if !slices.Contains(unique, id) {
			unique = append(unique, id)
		}
	}
	out.CandidateAssets = unique
	out.InheritVoice = inheritVoice && out.Parent != nil && len(fields["voice_asset_id"]) == 0
	return out, nil
}

type StoryboardShot struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Description  string           `json:"description"`
	ShotSize     string           `json:"shot_size"`
	CameraMotion string           `json:"camera_motion"`
	Duration     *float64         `json:"duration"`
	Dialogue     string           `json:"dialogue"`
	Sound        string           `json:"sound"`
	Source       *ScriptReference `json:"source"`
	Previs       json.RawMessage  `json:"previs"`
	ImageNode    *string          `json:"image_node_id"`
	VideoNode    *string          `json:"video_node_id"`
	CardIDs      []string         `json:"card_ids"`
	OriginNode   *string          `json:"origin_node_id"`
}
type StoryboardInput struct {
	Expected jsonio.Integer64 `json:"expected_revision"`
	Shots    []StoryboardShot `json:"shots"`
}

func DecodeStoryboard(raw json.RawMessage) (StoryboardInput, error) {
	var fields map[string]json.RawMessage
	var out StoryboardInput
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return out, fault.New(422, "validation_error", "需要分镜文档")
	}
	for key := range fields {
		if key != "expected_revision" && key != "shots" {
			return out, fault.New(422, "validation_error", "分镜文档字段无效")
		}
	}
	if len(fields["expected_revision"]) == 0 || json.Unmarshal(fields["expected_revision"], &out.Expected) != nil || out.Expected < 0 {
		return out, fault.New(422, "validation_error", "需要非负分镜版本")
	}
	if len(fields["shots"]) == 0 {
		fields["shots"] = json.RawMessage(`[]`)
	}
	normalized, err := contracts.Read("StoryboardOut", map[string]any{"revision": out.Expected, "shots": fields["shots"]})
	if err != nil {
		return out, err
	}
	var doc struct {
		Shots []StoryboardShot `json:"shots"`
	}
	if err = json.Unmarshal(normalized, &doc); err != nil {
		return out, err
	}
	out.Shots = doc.Shots
	ids := map[string]bool{}
	for i := range out.Shots {
		shot := &out.Shots[i]
		shot.Title = textutil.Trim(shot.Title)
		if shot.Title == "" || ids[shot.ID] {
			return out, fault.New(422, "validation_error", "分镜名称为空或标识重复")
		}
		ids[shot.ID] = true
		cards := map[string]bool{}
		for _, id := range shot.CardIDs {
			if cards[id] {
				return out, fault.New(422, "validation_error", "分镜关联的设定卡不能重复")
			}
			cards[id] = true
		}
		if src := shot.Source; src != nil {
			if (src.Start == nil) != (src.End == nil) || src.Start != nil && (*src.Start < 0 || *src.End <= *src.Start || *src.End > 12000) {
				return out, fault.New(422, "visual_storyboard_source", "剧本定位范围无效")
			}
		}
		if len(shot.Previs) > 0 && string(shot.Previs) != "null" {
			if err := validateShotOverrides(shot.Previs); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}
func validateShotOverrides(raw json.RawMessage) error {
	var doc struct {
		Overrides map[string]any `json:"overrides"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return fault.New(422, "visual_storyboard_reference", "预演镜头格式无效")
	}
	bad := func() error {
		return fault.New(422, "visual_storyboard_reference", "镜头覆盖不能修改共享素材或舞台结构")
	}
	for key := range doc.Overrides {
		if !slices.Contains([]string{"objects", "cameras", "timeline", "view", "life"}, key) {
			return bad()
		}
	}
	encoded, _ := json.Marshal(doc.Overrides)
	if len(encoded) > 256<<10 {
		return bad()
	}
	var walk func(any, int) error
	walk = func(v any, depth int) error {
		if depth > 30 {
			return bad()
		}
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				if slices.Contains([]string{"asset", "url", "path", "provider", "kiln", "sourceUrl"}, k) {
					return bad()
				}
				if err := walk(c, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, c := range x {
				if err := walk(c, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(doc.Overrides, 0); err != nil {
		return err
	}
	for key, value := range doc.Overrides {
		switch key {
		case "objects", "cameras":
			list, ok := value.([]any)
			max := 120
			if key == "objects" {
				max = 2000
			}
			if !ok || len(list) > max {
				return bad()
			}
			ids := map[string]bool{}
			for _, value := range list {
				item, ok := value.(map[string]any)
				if !ok {
					return bad()
				}
				id, ok := item["id"].(string)
				if !ok || id == "" || ids[id] {
					return bad()
				}
				ids[id] = true
				if key == "objects" {
					for k, v := range item {
						if !slices.Contains([]string{"id", "position", "rotation", "navigation"}, k) {
							return bad()
						}
						if k == "position" || k == "rotation" {
							vec, ok := v.(map[string]any)
							if !ok || len(vec) != 3 {
								return bad()
							}
							for _, axis := range []string{"x", "y", "z"} {
								n, ok := vec[axis].(float64)
								if !ok || n < -10000 || n > 10000 {
									return bad()
								}
							}
						}
					}
				}
			}
		default:
			if _, ok := value.(map[string]any); !ok {
				return bad()
			}
		}
	}
	return nil
}
