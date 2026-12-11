package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

func savedResultTask(job generation.Job) (protocol.Task, error) {
	var task protocol.Task
	d := json.NewDecoder(bytes.NewReader(job.Record.Envelope.Value))
	d.UseNumber()
	if job.Record.Status != "completed" || d.Decode(&task) != nil {
		return task, intakeConflict()
	}
	_, err := savedGenerationResult(job, task)
	return task, err
}

// AuthorizeResultRecovery is an explicit new owner authorization for this one
// saved successful result. It neither changes the original intake actor nor
// creates an IssuePermit. Old Source retry assertions are deliberately refused.
func (s *GenerationResults) AuthorizeResultRecovery(ctx context.Context, subject generationrun.Subject, job generation.Job) error {
	fresh, err := s.currentResultFresh(subject, job)
	if err != nil {
		return err
	}
	if err = fresh(ctx); err != nil {
		return err
	}
	current, err := s.Intakes.NativeGenerationJob(ctx, subject.Owner, job.Record.ID)
	if err != nil {
		return err
	}
	if !sameResultJob(job, current) {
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
	actor, err := subject.Actor.PrivateJSON()
	if err != nil {
		return err
	}
	if err = fresh(ctx); err != nil {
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
		a, err := resultDispatchAssertion(ctx, tx, loaded, req)
		if err != nil {
			return err
		}
		a.RecoveryActor = actor
		var status string
		var revision int64
		if err = tx.QueryRowContext(ctx, `SELECT status,revision FROM visual_generation_tasks WHERE id=? AND owner_user_id=?`, job.Record.ID, subject.Owner).Scan(&status, &revision); err != nil {
			return err
		}
		if status == "cancelled" {
			return intakeConflict()
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_dispatches SET retry_assertion=? WHERE task_id=? AND owner_user_id=?`, string(raw), job.Record.ID, subject.Owner); err != nil {
			return err
		}
		if status == "completed" {
			return nil
		}
		// A successful saved Outcome proves the old local failure was publication
		// trouble, not an upstream rejection. Keep that Outcome immutable.
		return canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET status='processing',error_message=NULL,result_url=?,completed_at=NULL,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND revision=?`, "core:"+task.ID, stamp(), job.Record.ID, subject.Owner, revision)
	})
	if err != nil {
		return err
	}
	return fresh(ctx)
}

func (s *GenerationResults) currentResultFresh(subject generationrun.Subject, job generation.Job) (func(context.Context) error, error) {
	if s == nil || s.Intakes == nil || s.Jobs == nil || subject.Owner != job.Record.Owner || !subject.Actor.MatchesIdentity(subject.Owner, "dsh-visual-workshop") {
		return nil, intakeConflict()
	}
	return func(ctx context.Context) error { return subject.Actor.Refresh(ctx, s.Jobs, subject.Token) }, nil
}
