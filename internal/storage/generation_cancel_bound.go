package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"time"
)

// cancelBound accepts only a live, single-consumption public SDK capability.
// Persisted cancelled Task DTOs cannot be promoted into this operation.
func (s *GenerationCancels) cancelBound(ctx context.Context, subject generationrun.Subject, job generation.Job, expected json.Number) error {
	if s.Core == nil {
		return fault.New(503, "generation_queue_cancel_unavailable", "Core排队取消回执端口尚未连接")
	}
	cap, err := s.Core.CancelQueued(ctx, subject.Token, job.Record.TaskID)
	if err != nil {
		var problem *fault.Error
		if errors.As(err, &problem) && (problem.Status == 401 || problem.Status == 403 || problem.Status == 409) {
			return err
		}
		return fault.New(503, "visual_generation_unavailable", "生成取消回执尚未确认，请核对原任务")
	}
	receipt := cap.Task()
	if _, err = generation.CheckTaskReceipt(job.Record, receipt); err != nil {
		return queuedCancelConflict
	}
	if receipt.Status != "cancelled" || receipt.Outcome != nil {
		return queuedCancelConflict
	}
	raw, err := subject.Actor.PrivateJSON()
	if err != nil {
		return err
	}
	var actor struct {
		Identity struct {
			AccountID string `json:"account_id"`
			OwnerID   string `json:"owner_id"`
		} `json:"identity"`
	}
	if json.Unmarshal(raw, &actor) != nil || actor.Identity.AccountID == "" || actor.Identity.OwnerID != subject.Owner || cap.AccountID() != actor.Identity.AccountID {
		return fault.New(403, "forbidden", "排队取消账号范围不匹配")
	}
	// A confirmed, already-authorized cancellation is a local fact even when its
	// browser disconnects/revokes. Never send another task action from this path.
	authorizationErr := subject.Actor.Refresh(ctx, s.Jobs, subject.Token)
	settle, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	_, err = s.Intakes.DispatchStore().FinalizeQueuedCancellation(settle, job.Record, actor.Identity.AccountID, cap, func(tx *sql.Tx, current dispatch.Record) error {
		job.Record = current
		return cancelSourceRow(settle, tx, job, expected)
	})
	if err != nil {
		return err
	}
	return authorizationErr
}
