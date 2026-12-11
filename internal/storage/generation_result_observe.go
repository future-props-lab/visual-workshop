package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

// GenerationResults owns Visual's business projections only. No original or
// paid request is issued by Observe/Unconfirmed. Publish is wired separately.
type GenerationResults struct {
	Intakes *GenerationIntakes
	Jobs    *apphost.BackgroundJobs
	Files   GenerationResultFiles
}

func (s *GenerationResults) resultFresh(ctx context.Context, subject generationrun.Subject, job generation.Job) (func(context.Context) error, error) {
	base, err := s.currentResultFresh(subject, job)
	if err != nil {
		return nil, err
	}
	stored, err := s.Intakes.NativeGenerationJob(ctx, job.Record.Owner, job.Record.ID)
	if err != nil || !sameResultJob(job, stored) {
		return nil, intakeConflict()
	}
	wanted, err := stored.Intake.Actor.PrivateJSON()
	if err != nil {
		return nil, err
	}
	actual, err := subject.Actor.PrivateJSON()
	if err != nil {
		return nil, err
	}
	if bytes.Equal(wanted, actual) {
		return base, nil
	}
	check := func(ctx context.Context) error {
		current, err := s.Intakes.NativeGenerationJob(ctx, job.Record.Owner, job.Record.ID)
		if err != nil || !sameResultJob(job, current) {
			return intakeConflict()
		}
		task, err := savedResultTask(current)
		if err != nil {
			return err
		}
		req, err := savedGenerationResult(current, task)
		if err != nil {
			return err
		}
		a, err := resultDispatchAssertion(ctx, s.Intakes.projects.db, current, req)
		if err != nil || !bytes.Equal(a.RecoveryActor, actual) {
			return intakeConflict()
		}
		return nil
	}
	if err = check(ctx); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		if err := base(ctx); err != nil {
			return err
		}
		return check(ctx)
	}, nil
}

func sameResultJob(old, current generation.Job) bool {
	return old.Record.ID == current.Record.ID && old.Record.Owner == current.Record.Owner && old.Record.Fingerprint == current.Record.Fingerprint && old.Intake.Plan.Digest() == current.Intake.Plan.Digest() && old.Intake.RequestID == current.Intake.RequestID
}
func observationCursor(task protocol.Task) (int64, error) {
	if math.IsNaN(task.UpdatedAt) || math.IsInf(task.UpdatedAt, 0) || task.UpdatedAt < 0 || task.UpdatedAt > float64(math.MaxInt64)/1e6 {
		return 0, intakeConflict()
	}
	return int64(task.UpdatedAt * 1e6), nil
}
func terminalGeneration(status string) bool {
	return status == "completed" || status == "failed" || status == "cancelled"
}

// Observe projects only a fresh, bound Core receipt. Completed-without-outcome
// remains unknown. Confirmed receipts must first be stored by the Manager in
// dispatch.Value; a read status or network exception is never completion proof.
func (s *GenerationResults) Observe(ctx context.Context, subject generationrun.Subject, job generation.Job, task protocol.Task) error {
	fresh, err := s.resultFresh(ctx, subject, job)
	if err != nil {
		return err
	}
	if err := fresh(ctx); err != nil {
		return err
	}
	confirmed, err := generation.CheckTaskReceipt(job.Record, task)
	if err != nil {
		return err
	}
	cursor, err := observationCursor(task)
	if err != nil {
		return err
	}
	if task.Progress < 0 || task.Progress > 100 || len(task.ProviderTaskID) > 255 {
		return intakeConflict()
	}
	current, err := s.Intakes.NativeGenerationJob(ctx, job.Record.Owner, job.Record.ID)
	if err != nil {
		return err
	}
	if !sameResultJob(job, current) {
		return intakeConflict()
	}
	if confirmed, err = generation.CheckTaskReceipt(current.Record, task); err != nil {
		return err
	}
	if current.Record.Status == "completed" && !confirmed {
		// A later uncertain read cannot erase a previously saved confirmation.
		if _, err := savedResultTask(current); err == nil {
			return fresh(ctx)
		}
	}
	if confirmed {
		if current.Record.Status != "completed" {
			return intakeConflict()
		}
		var saved protocol.Task
		decoder := json.NewDecoder(bytes.NewReader(current.Record.Envelope.Value))
		decoder.UseNumber()
		if decoder.Decode(&saved) != nil {
			return intakeConflict()
		}
		known, err := generation.CheckTaskReceipt(current.Record, saved)
		a, _ := json.Marshal(saved.Outcome)
		b, _ := json.Marshal(task.Outcome)
		if err != nil || !known || !bytes.Equal(a, b) {
			return intakeConflict()
		}
	}
	if err := fresh(ctx); err != nil {
		return err
	}
	err = sqlite.Transaction(ctx, s.Intakes.projects.db, func(tx *sql.Tx) error {
		loaded, _, err := readNativeGenerationJob(ctx, tx, current.Record.Owner, current.Record.ID, current.Record)
		if err != nil {
			return err
		}
		if !sameResultJob(current, loaded) {
			return intakeConflict()
		}
		var state string
		var revision, previous int64
		var progress int
		var provider, errorText, resultURL sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT t.status,t.revision,t.progress,t.provider_task_id,t.error_message,t.result_url,d.provider_revision FROM visual_generation_tasks t JOIN visual_generation_dispatches d ON d.task_id=t.id WHERE t.id=? AND t.owner_user_id=?`, job.Record.ID, job.Record.Owner).Scan(&state, &revision, &progress, &provider, &errorText, &resultURL, &previous); err != nil {
			return err
		}
		if terminalGeneration(state) {
			return nil
		}
		if !confirmed && cursor <= previous {
			return nil
		}
		next, message, url := state, "", ""
		switch {
		case confirmed && (task.Status == "cancelled" || task.Status == "interrupted"):
			next = "cancelled"
		case confirmed && task.Outcome.Status == "failed":
			next = "failed"
			message = task.Outcome.Error.PublicMessage()
		case confirmed && task.Outcome.Status == "completed":
			next = "processing"
			url = "core:" + task.ID
		default:
			switch task.Status {
			case "queued", "pending", "processing":
				next = task.Status
			case "running", "submitting", "recoverable":
				next = "processing"
			default:
				next = "processing"
				message = "生成回执尚未确认；保留原任务，不自动重新提交"
			}
		}
		var newProvider, newError, newURL any
		if task.ProviderTaskID != "" {
			newProvider = task.ProviderTaskID
		}
		if message != "" {
			newError = message
		}
		if url != "" {
			newURL = url
		}
		newProgress := task.Progress
		if confirmed && task.Outcome.Status == "completed" {
			newProgress = 100
		}
		if state == next && progress == newProgress && provider.String == task.ProviderTaskID && errorText.String == message && resultURL.String == url && cursor <= previous {
			return nil
		}
		now := stamp()
		var completed any
		if terminalGeneration(next) {
			completed = now
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET status=?,progress=?,provider_task_id=?,error_message=?,result_url=?,completed_at=?,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND revision=?`, next, newProgress, newProvider, newError, newURL, completed, now, job.Record.ID, job.Record.Owner, revision); err != nil {
			return err
		}
		if cursor < previous {
			cursor = previous
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_generation_dispatches SET provider_revision=?,checked_at=? WHERE task_id=? AND owner_user_id=?`, cursor, now, job.Record.ID, job.Record.Owner); err != nil {
			return err
		}
		return refreshGenerationBatch(ctx, tx, loaded.Intake)
	})
	if err != nil {
		return err
	}
	return fresh(ctx)
}

// Unconfirmed is a private safe projection even after actor revocation. It
// performs no outside IO and records no arbitrary error text, URL or credential.
func (s *GenerationResults) Unconfirmed(ctx context.Context, job generation.Job, cause error) error {
	if cause == nil {
		return nil
	}
	if s == nil || s.Intakes == nil {
		return intakeConflict()
	}
	current, err := s.Intakes.NativeGenerationJob(ctx, job.Record.Owner, job.Record.ID)
	if err != nil {
		return err
	}
	if !sameResultJob(job, current) {
		return intakeConflict()
	}
	return sqlite.Transaction(ctx, s.Intakes.projects.db, func(tx *sql.Tx) error {
		loaded, _, err := readNativeGenerationJob(ctx, tx, current.Record.Owner, current.Record.ID, current.Record)
		if err != nil {
			return err
		}
		if !sameResultJob(current, loaded) {
			return intakeConflict()
		}
		var status string
		var revision int64
		var text sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT status,revision,error_message FROM visual_generation_tasks WHERE id=? AND owner_user_id=?`, job.Record.ID, job.Record.Owner).Scan(&status, &revision, &text); err != nil {
			return err
		}
		if terminalGeneration(status) {
			return nil
		}
		const message = "生成回执或结果交付尚未确认；原任务与已确认结果保留，不自动重新提交"
		if text.Valid && text.String == message {
			return nil
		}
		return canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET error_message=?,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND revision=?`, message, stamp(), job.Record.ID, job.Record.Owner, revision)
	})
}

func refreshGenerationBatch(ctx context.Context, tx *sql.Tx, intake generation.StoredIntake) error {
	if intake.Batch == nil {
		return nil
	}
	tasks, err := intake.Plan.Tasks()
	if err != nil {
		return err
	}
	completed, failed, cancelled, queued := 0, 0, 0, 0
	for _, task := range tasks {
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM visual_generation_tasks WHERE id=? AND owner_user_id=? AND project_id=?`, task.ID, intake.Plan.Owner(), intake.Plan.Project()).Scan(&state); err != nil {
			return err
		}
		switch state {
		case "completed":
			completed++
		case "failed":
			failed++
		case "cancelled":
			cancelled++
		case "queued":
			queued++
		}
	}
	state, message := "processing", ""
	if queued == len(tasks) {
		state = "queued"
	}
	if completed+failed+cancelled == len(tasks) {
		switch {
		case cancelled > 0:
			state = "cancelled"
		case failed > 0:
			state = "failed"
		case intake.Batch.GridOutput == "nodes":
			state = "completed"
		default:
			message = "子任务已完成，等待真实网格合成；尚未生成合图"
		}
	}
	if terminalGeneration(state) && (failed > 0 || cancelled > 0) {
		message = fmt.Sprintf("%d 个子任务失败，%d 个子任务取消", failed, cancelled)
	}
	var oldState string
	var oldCompleted, oldFailed, oldCancelled int
	var oldError sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT status,completed_count,failed_count,cancelled_count,error_message FROM visual_generation_batches WHERE id=? AND owner_user_id=?`, intake.Plan.ID(), intake.Plan.Owner()).Scan(&oldState, &oldCompleted, &oldFailed, &oldCancelled, &oldError); err != nil {
		return err
	}
	if terminalGeneration(oldState) || oldState == state && oldCompleted == completed && oldFailed == failed && oldCancelled == cancelled && oldError.String == message {
		return nil
	}
	var finished, publicError any
	if terminalGeneration(state) {
		finished = stamp()
	}
	if message != "" {
		publicError = message
	}
	return canvasWriteOne(ctx, tx, `UPDATE visual_generation_batches SET status=?,completed_count=?,failed_count=?,cancelled_count=?,error_message=?,completed_at=?,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=?`, state, completed, failed, cancelled, publicError, finished, stamp(), intake.Plan.ID(), intake.Plan.Owner())
}
