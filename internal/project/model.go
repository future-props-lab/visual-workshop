// Package project owns Visual project values and application use cases.
package project

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"slices"
	"unicode/utf8"
)

type Project struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Official bool   `json:"is_official"`
	Revision int64  `json:"revision"`
	Created  string `json:"created_at"`
	Updated  string `json:"updated_at"`
	Preview  any    `json:"preview"`
}
type CreateInput struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
}
type PatchInput struct {
	Expected *jsonio.Integer64 `json:"expected_revision"`
	Title    *string           `json:"title"`
	Kind     *string           `json:"kind"`
	Status   *string           `json:"status"`
}
type Canvas struct {
	ProjectID  string          `json:"project_id"`
	Nodes      json.RawMessage `json:"nodes"`
	Edges      json.RawMessage `json:"edges"`
	Categories json.RawMessage `json:"categories"`
	Groups     json.RawMessage `json:"groups"`
	Cards      []string        `json:"project_card_ids"`
	Revision   int64           `json:"revision"`
	Updated    string          `json:"updated_at"`
}

type GenerationQuery struct {
	Project, Node, Kind, Status string
	Page, PageSize              int
	CurrentNodes                bool
}

func DefaultCategories() json.RawMessage {
	return json.RawMessage(`[{"id":"character","name":"人设","groups":[]},{"id":"scene","name":"场景","groups":[]},{"id":"storyboard","name":"分镜","groups":[]}]`)
}
func CleanTitle(value string) (string, error) {
	if utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 120 || textutil.Trim(value) == "" {
		return "", fault.New(422, "validation_error", "项目名称不能为空或超过120个字符")
	}
	return textutil.Trim(value), nil
}

type Repository interface {
	List(context.Context, string) ([]Project, error)
	Get(context.Context, string, string) (Project, error)
	Create(context.Context, string, string, CreateInput, func(context.Context) error) (Project, error)
	Patch(context.Context, string, string, PatchInput, func(context.Context) error) (Project, error)
	Canvas(context.Context, string, string) (Canvas, error)
}
type Service struct{ Repository Repository }

func (s Service) Create(ctx context.Context, owner, request string, in CreateInput, fresh func(context.Context) error) (Project, error) {
	name, err := CleanTitle(in.Title)
	if err != nil {
		return Project{}, err
	}
	in.Title = name
	if !slices.Contains([]string{"image", "video", "canvas"}, in.Kind) {
		return Project{}, fault.New(422, "validation_error", "项目类型无效")
	}
	return s.Repository.Create(ctx, owner, request, in, fresh)
}
func (s Service) Patch(ctx context.Context, owner, id string, in PatchInput, fresh func(context.Context) error) (Project, error) {
	if in.Expected == nil || *in.Expected < 0 || (in.Title == nil && in.Kind == nil && in.Status == nil) {
		return Project{}, fault.New(422, "validation_error", "需要项目版本和修改字段")
	}
	if in.Title != nil {
		value, err := CleanTitle(*in.Title)
		if err != nil {
			return Project{}, err
		}
		in.Title = &value
	}
	if in.Kind != nil && !slices.Contains([]string{"image", "video", "canvas"}, *in.Kind) || in.Status != nil && !slices.Contains([]string{"draft", "completed"}, *in.Status) {
		return Project{}, fault.New(422, "validation_error", "项目类型或状态无效")
	}
	return s.Repository.Patch(ctx, owner, id, in, fresh)
}
