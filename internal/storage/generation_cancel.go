package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type QueuedGenerationCore interface {
	CancelQueued(context.Context, string, string) (client.QueuedCancellation, error)
}
type GenerationCancels struct {
	Intakes *GenerationIntakes
	Jobs    *apphost.BackgroundJobs
	Core    QueuedGenerationCore
}

var queuedCancelConflict = errors.New("generation queue cancellation conflict")

func (s *GenerationCancels) cancelConflict(ctx context.Context, owner, id string) error {
	raw, err := s.Intakes.projects.Generation(ctx, owner, id, false)
	if err != nil {
		return err
	}
	return &fault.Error{Status: 409, Code: "generation_cancel_conflict", Detail: "任务已变化或已开始提交，请刷新后重试", Current: raw}
}
func cancelUnissued(runtime generationJobRuntime, kind string, expected json.Number) bool {
	return (kind == "image" || kind == "video") && runtime.status == "queued" && strconv.FormatInt(runtime.revision, 10) == expected.String() && runtime.progress == 0 && !runtime.providerTask.Valid && !runtime.submitted.Valid && !runtime.completed.Valid && !runtime.url.Valid && !runtime.asset.Valid && !runtime.errorText.Valid && !runtime.execution.Valid
}
func (s *GenerationCancels) cancelSnapshot(ctx context.Context, owner, id string) (generation.Job, generationJobRuntime, string, error) {
	job, err := s.Intakes.NativeGenerationJob(ctx, owner, id)
	if err != nil {
		return generation.Job{}, generationJobRuntime{}, "", err
	}
	tx, err := s.Intakes.projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return generation.Job{}, generationJobRuntime{}, "", err
	}
	defer tx.Rollback()
	current, runtime, err := readNativeGenerationJob(ctx, tx, owner, id, job.Record)
	if err != nil {
		return generation.Job{}, runtime, "", err
	}
	var kind string
	err = tx.QueryRowContext(ctx, `SELECT generation_kind FROM visual_generation_tasks WHERE owner_user_id=? AND id=?`, owner, id).Scan(&kind)
	return current, runtime, kind, err
}
func cancelSourceRow(ctx context.Context, tx *sql.Tx, job generation.Job, expected json.Number) error {
	current, runtime, err := readNativeGenerationJob(ctx, tx, job.Record.Owner, job.Record.ID, job.Record)
	if err != nil {
		return err
	}
	var kind string
	if err = tx.QueryRowContext(ctx, `SELECT generation_kind FROM visual_generation_tasks WHERE owner_user_id=? AND id=?`, job.Record.Owner, job.Record.ID).Scan(&kind); err != nil {
		return err
	}
	if !sameResultJob(job, current) || !cancelUnissued(runtime, kind, expected) {
		return queuedCancelConflict
	}
	now := stamp()
	if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET status='cancelled',completed_at=?,error_message=NULL,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND project_id=? AND status='queued' AND revision=? AND progress=0 AND provider_task_id IS NULL AND submitted_at IS NULL AND completed_at IS NULL AND result_url IS NULL AND result_asset_id IS NULL AND error_message IS NULL AND execution_info IS NULL`, now, now, job.Record.ID, job.Record.Owner, job.Intake.Plan.Project(), runtime.revision); err != nil {
		return err
	}
	var status string
	var revision int64
	var completed, updated, errorText sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT status,revision,CAST(completed_at AS TEXT),CAST(updated_at AS TEXT),error_message FROM visual_generation_tasks WHERE owner_user_id=? AND id=?`, job.Record.Owner, job.Record.ID).Scan(&status, &revision, &completed, &updated, &errorText); err != nil {
		return err
	}
	if status != "cancelled" || revision != runtime.revision+1 || completed.String != now || updated.String != now || errorText.Valid {
		return queuedCancelConflict
	}
	return refreshGenerationBatch(ctx, tx, current.Intake)
}

// Cancel authorizes the current owner actor, not the original admission actor.
// It never adopts legacy tasks or sends a general driver cancellation request.
func (s *GenerationCancels) Cancel(ctx context.Context, subject generationrun.Subject, id string, expected json.Number) (json.RawMessage, error) {
	if s == nil || s.Intakes == nil || s.Intakes.projects == nil || s.Jobs == nil {
		return nil, fault.New(503, "visual_generation_unavailable", "生成取消入口尚未连接")
	}
	if !subject.Actor.MatchesIdentity(subject.Owner, "dsh-visual-workshop") || subject.Token == "" {
		return nil, fault.New(403, "forbidden", "需要当前账号取消权限")
	}
	fresh := func() error { return subject.Actor.Refresh(ctx, s.Jobs, subject.Token) }
	if err := fresh(); err != nil {
		return nil, err
	}
	job, runtime, kind, err := s.cancelSnapshot(ctx, subject.Owner, id)
	if err != nil {
		return nil, s.cancelConflict(ctx, subject.Owner, id)
	}
	if !cancelUnissued(runtime, kind, expected) {
		return nil, s.cancelConflict(ctx, subject.Owner, id)
	}
	empty := len(job.Record.Envelope.Value) == 0 || bytes.Equal(bytes.TrimSpace(job.Record.Envelope.Value), []byte("null"))
	if !empty {
		return nil, s.cancelConflict(ctx, subject.Owner, id)
	}
	if err = fresh(); err != nil {
		return nil, err
	}
	if job.Record.Status == "prepared" && job.Record.TaskID == "" {
		if !runtime.unissued() {
			return nil, s.cancelConflict(ctx, subject.Owner, id)
		}
		_, err = s.Intakes.DispatchStore().CancelPrepared(ctx, job.Record, func(tx *sql.Tx, current dispatch.Record) error {
			job.Record = current
			return cancelSourceRow(ctx, tx, job, expected)
		})
	} else if job.Record.Status == "bound" && job.Record.TaskID != "" {
		err = s.cancelBound(ctx, subject, job, expected)
	} else {
		return nil, s.cancelConflict(ctx, subject.Owner, id)
	}
	if err != nil {
		var uncertain *sqlite.CommitError
		if errors.As(err, &uncertain) {
			return nil, errors.Join(fault.New(503, "generation_cancel_unconfirmed", "本地取消提交结果尚未确认，请核对原任务"), err)
		}
		var problem *fault.Error
		if errors.As(err, &problem) && problem.Status != 409 {
			return nil, err
		}
		return nil, s.cancelConflict(ctx, subject.Owner, id)
	}
	if err = fresh(); err != nil {
		return nil, err
	}
	return s.Intakes.projects.Generation(ctx, subject.Owner, id, false)
}
