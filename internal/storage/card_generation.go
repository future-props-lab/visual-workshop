package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"github.com/google/uuid"
)

type CardGenerationInput struct {
	RequestID string           `json:"request_id"`
	Expected  jsonio.Integer64 `json:"expected_revision"`
	ModelID   string           `json:"model_id"`
	Prompt    string           `json:"prompt"`
	Size      string           `json:"size"`
}

type CardGenerationIntake interface {
	Create(context.Context, generationrun.Subject, string, string, json.RawMessage, *generation.Batch) (generation.Admission, error)
}

type CardGenerationScheduler interface {
	Ready(context.Context) error
	Enqueue(generationrun.Subject, generation.Admission) (int, error)
}

type CardGenerations struct {
	Projects  *Projects
	Intake    CardGenerationIntake
	Scheduler CardGenerationScheduler
}

func cardGenerationScope(owner, project, card string, input CardGenerationInput) (operations.Scope, error) {
	raw, err := json.Marshal(map[string]any{"card_id": card, "request_id": input.RequestID, "expected_revision": input.Expected, "model_id": input.ModelID, "prompt": input.Prompt, "size": input.Size})
	if err != nil {
		return operations.Scope{}, err
	}
	return operations.Scope{Owner: owner, Kind: "visual", Resource: "card-generation:" + project, Request: input.RequestID, Fingerprint: digest(string(raw))}, nil
}

// Generate submits one image task for the current card revision and records the
// candidate on that card after the intake admits it.
func (s CardGenerations) Generate(ctx context.Context, subject generationrun.Subject, project, card string, input CardGenerationInput) (json.RawMessage, error) {
	if s.Projects == nil || s.Projects.db == nil || s.Intake == nil || s.Scheduler == nil {
		return nil, fault.New(503, "generation_intake_unavailable", "生成任务入口尚未连接")
	}
	if _, err := uuid.Parse(input.RequestID); err != nil || input.Expected < 0 {
		return nil, fault.New(422, "validation_error", "设定卡生成请求无效")
	}
	input.Prompt = textutil.Trim(input.Prompt)
	if input.ModelID == "" || utf8.RuneCountInString(input.Prompt) < 1 || utf8.RuneCountInString(input.Prompt) > 6000 || len(input.Size) > 32 {
		return nil, fault.New(422, "validation_error", "设定卡生成请求无效")
	}
	if err := s.Scheduler.Ready(ctx); err != nil {
		return nil, err
	}
	scope, err := cardGenerationScope(subject.Owner, project, card, input)
	if err != nil {
		return nil, err
	}
	if prior, found, err := operations.Lookup(ctx, s.Projects.db, scope); err != nil {
		return nil, err
	} else if found {
		var receipt struct {
			TaskID string `json:"task_id"`
		}
		if json.Unmarshal(prior, &receipt) != nil || receipt.TaskID == "" {
			return nil, fault.New(409, "operation_result_erased", "原生成任务已不可用")
		}
		return s.replay(ctx, subject.Owner, project, receipt.TaskID)
	}
	if _, err := s.Projects.Get(ctx, subject.Owner, project); err != nil {
		return nil, err
	}
	row, err := cardGenerationRow(ctx, s.Projects.db, subject.Owner, card)
	if err != nil {
		return nil, err
	}
	if err := validateCardGeneration(row, input.Expected); err != nil {
		return nil, err
	}
	arguments := map[string]any{"kind": "image", "model_id": input.ModelID, "prompt": input.Prompt, "reference_asset_ids": []string{}}
	if input.Size != "" {
		arguments["size"] = input.Size
	}
	if parent := fieldString(row.data, "parent_asset_id"); parent != "" {
		arguments["reference_asset_ids"] = []string{parent}
	}
	task, err := json.Marshal(arguments)
	if err != nil {
		return nil, err
	}
	if _, err := s.Projects.Get(ctx, subject.Owner, project); err != nil {
		return nil, err
	}
	if err := operations.Reserve(ctx, s.Projects.db, scope); err != nil {
		return nil, err
	}
	admission, err := s.Intake.Create(ctx, subject, input.RequestID, project, task, nil)
	if err != nil {
		return nil, err
	}
	taskID := admissionTaskID(admission)
	if taskID == "" {
		return nil, fault.New(503, "generation_response_unconfirmed", "原任务已保留，请按固定请求编号核对")
	}
	if err := s.complete(ctx, subject.Owner, card, input, scope, taskID); err != nil {
		return nil, err
	}
	if _, err := s.Scheduler.Enqueue(subject, admission); err != nil {
		return nil, err
	}
	if len(admission.Result) == 0 || !json.Valid(admission.Result) {
		return nil, fault.New(503, "generation_response_unconfirmed", "原任务已保留，请按固定请求编号核对")
	}
	return admission.Result, nil
}

func (s CardGenerations) replay(ctx context.Context, owner, project, taskID string) (json.RawMessage, error) {
	var storedProject string
	err := s.Projects.db.QueryRowContext(ctx, `SELECT project_id FROM visual_generation_tasks WHERE owner_user_id=? AND id=?`, owner, taskID).Scan(&storedProject)
	if errors.Is(err, sql.ErrNoRows) || err == nil && storedProject != project {
		return nil, fault.New(404, "not_found", "生成任务已不可用")
	}
	if err != nil {
		return nil, err
	}
	return s.Projects.Generation(ctx, owner, taskID, false)
}

func (s CardGenerations) complete(ctx context.Context, owner, card string, input CardGenerationInput, scope operations.Scope, taskID string) error {
	return sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		row, err := cardGenerationRow(ctx, tx, owner, card)
		if err != nil {
			return err
		}
		if err := validateCardGeneration(row, input.Expected); err != nil {
			return err
		}
		tasks := stringSlice(row.data["candidate_task_ids"])
		for _, id := range tasks {
			if id == taskID {
				return operations.Record(ctx, tx, scope, map[string]string{"task_id": taskID})
			}
		}
		tasks = append(tasks, taskID)
		data := map[string]any{}
		for key, value := range row.data {
			data[key] = value
		}
		data["candidate_task_ids"] = tasks
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), row.revision+1, owner, card, row.revision)
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return fault.New(409, "visual_card_conflict", "设定卡已更新，请保存后重试")
		}
		return operations.Record(ctx, tx, scope, map[string]string{"task_id": taskID})
	})
}

type cardGenerationRowValue struct {
	revision int64
	data     map[string]any
}

func cardGenerationRow(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner, card string) (cardGenerationRowValue, error) {
	var raw string
	var out cardGenerationRowValue
	err := q.QueryRowContext(ctx, `SELECT revision,data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, card).Scan(&out.revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, fault.New(404, "not_found", "设定卡不存在")
	}
	if err != nil {
		return out, err
	}
	if json.Unmarshal([]byte(raw), &out.data) != nil {
		return out, fault.New(409, "card_invalid", "原设定卡结构无效，请保留原件后核对")
	}
	return out, nil
}

func validateCardGeneration(row cardGenerationRowValue, expected jsonio.Integer64) error {
	if row.revision != int64(expected) || cardArchived(row.data) {
		return fault.New(409, "visual_card_conflict", "设定卡已更新，请保存后重试")
	}
	if len(stringSlice(row.data["candidate_task_ids"])) >= 80 {
		return fault.New(409, "visual_card_task_limit", "设定卡最多保留 80 个生成任务")
	}
	return nil
}

func admissionTaskID(admission generation.Admission) string {
	if len(admission.Records) > 0 && admission.Records[0].TaskID != "" {
		return admission.Records[0].TaskID
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(admission.Result, &result) == nil {
		return result.ID
	}
	return ""
}

func stringSlice(value any) []string {
	list, _ := value.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
