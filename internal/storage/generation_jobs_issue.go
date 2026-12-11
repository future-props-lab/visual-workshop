package storage

import (
	"bytes"
	"context"
	"database/sql"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

// MarkGenerationIssuing is a local projection fence, not an execution permit.
// Only the Manager holding this admission's opaque dispatch permit calls it;
// the Core Runner independently requires that permit before any Submit IO.
func (s *GenerationIntakes) MarkGenerationIssuing(ctx context.Context, job generation.Job, actor apphost.BackgroundJobAuthorization) (out generation.Job, err error) {
	if job.Intake.Plan.Owner() == "" || job.Intake.Plan.Owner() != job.Record.Owner || !actor.MatchesIdentity(job.Record.Owner, "dsh-visual-workshop") {
		return out, intakeConflict()
	}
	rawActor, err := actor.PrivateJSON()
	if err != nil {
		return out, err
	}
	givenActor, err := job.Intake.Actor.PrivateJSON()
	if err != nil || !bytes.Equal(rawActor, givenActor) {
		return out, intakeConflict()
	}
	err = sqlite.Transaction(ctx, s.projects.db, func(tx *sql.Tx) error {
		current, runtime, err := readNativeGenerationJob(ctx, tx, job.Record.Owner, job.Record.ID, job.Record)
		if err != nil {
			return err
		}
		originalActor, err := current.Intake.Actor.PrivateJSON()
		if err != nil || !bytes.Equal(rawActor, originalActor) || current.Intake.Plan.Digest() != job.Intake.Plan.Digest() || current.Intake.RequestID != job.Intake.RequestID || current.Intake.State != job.Intake.State || !intakeSameBatch(current.Intake.Batch, job.Intake.Batch) {
			return intakeConflict()
		}
		if current.Record.Status != "prepared" || current.Record.TaskID != "" || len(current.Record.Envelope.Value) != 0 && !bytes.Equal(bytes.TrimSpace(current.Record.Envelope.Value), []byte("null")) || !runtime.unissued() {
			return intakeConflict()
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET status='submitting',revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND project_id=? AND status='queued' AND revision=0 AND progress=0 AND provider_task_id IS NULL AND submitted_at IS NULL AND completed_at IS NULL AND result_url IS NULL AND result_asset_id IS NULL AND error_message IS NULL AND execution_info IS NULL`, stamp(), job.Record.ID, job.Record.Owner, job.Intake.Plan.Project()); err != nil {
			return err
		}
		var after generationJobRuntime
		out, after, err = readNativeGenerationJob(ctx, tx, job.Record.Owner, job.Record.ID, job.Record)
		if err != nil {
			return err
		}
		if after.status != "submitting" || after.revision != 1 || after.progress != 0 || after.providerTask.Valid || after.submitted.Valid || after.completed.Valid || after.url.Valid || after.asset.Valid || after.errorText.Valid || after.execution.Valid {
			return intakeConflict()
		}
		return nil
	})
	if err != nil {
		return generation.Job{}, err
	}
	return out, nil
}
