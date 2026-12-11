package generationrun

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

type resultRecovery interface {
	AuthorizeResultRecovery(context.Context, Subject, generation.Job) error
}
type reconcileCore interface {
	ReconcileTask(context.Context, string, string) (protocol.Task, error)
}

func savedCoreTask(record dispatch.Record) (protocol.Task, error) {
	var task protocol.Task
	d := json.NewDecoder(bytes.NewReader(record.Envelope.Value))
	d.UseNumber()
	if record.Status != "completed" || d.Decode(&task) != nil || d.Decode(new(any)) != io.EOF {
		return task, conflict()
	}
	confirmed, err := generation.CheckTaskReceipt(record, task)
	if err != nil {
		return task, err
	}
	if !confirmed {
		return task, fault.New(503, "generation_task_unconfirmed", "原Core结果尚未确认，不重新提交")
	}
	return task, nil
}

// Recover is an explicit current-owner query and result-delivery operation.
// It contains no StartOwned or Submit call. Persisted prepared records never
// recover execution permission, including after a restart or a new login.
func (m *Manager) Recover(ctx context.Context, subject Subject, id string) error {
	if err := m.Ready(ctx); err != nil {
		return err
	}
	if !requestID.MatchString(id) || !subject.Actor.MatchesIdentity(subject.Owner, m.deps.Core.ApplicationID()) {
		return conflict()
	}
	authorizer, ok := m.deps.Results.(resultRecovery)
	if !ok {
		return fault.New(503, "generation_result_recovery_unavailable", "原结果恢复授权尚未连接")
	}
	key := subject.Owner + "\x00" + id
	m.mu.Lock()
	if m.closed || m.ctx.Err() != nil {
		m.mu.Unlock()
		return fault.New(409, "generation_service_stopping", "生成服务正在停止")
	}
	if m.active[key] {
		m.mu.Unlock()
		return fault.New(409, "generation_task_busy", "原任务正在执行或交付，请先读取原任务状态")
	}
	m.active[key] = true
	m.wg.Add(1)
	m.mu.Unlock()
	release := func() { m.mu.Lock(); delete(m.active, key); m.mu.Unlock(); m.wg.Done() }
	handedOff := false
	defer func() {
		if !handedOff {
			release()
		}
	}()
	query, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	fresh := func(ctx context.Context) error { return subject.Actor.Refresh(ctx, m.deps.Jobs, subject.Token) }
	if err := fresh(query); err != nil {
		return err
	}
	job, err := m.deps.Store.NativeGenerationJob(query, subject.Owner, id)
	if err != nil {
		return err
	}
	guard := guardedCore{Core: m.deps.Core, fresh: fresh}
	runner := dispatch.Runner{Store: m.deps.Store.DispatchStore(), Core: guard}
	var task protocol.Task
	if job.Record.Status == "completed" {
		task, err = savedCoreTask(job.Record)
	} else {
		record, readErr := runner.Reconcile(query, subject.Token, subject.Owner, id)
		if readErr != nil {
			return readErr
		}
		if record.TaskID == "" {
			return fault.New(503, "generation_task_unconfirmed", "未查到原Core任务；这不证明请求未执行，不会重新提交")
		}
		job.Record = record
		task, err = guard.Task(query, subject.Token, record.TaskID)
		if err != nil {
			return err
		}
		confirmed, checkErr := generation.CheckTaskReceipt(record, task)
		if checkErr != nil {
			return checkErr
		}
		if !confirmed && task.CanResume {
			if core, ok := m.deps.Core.(reconcileCore); ok {
				if err := fresh(query); err != nil {
					return err
				}
				task, err = core.ReconcileTask(query, subject.Token, task.ID)
				if err != nil {
					return err
				}
				confirmed, checkErr = generation.CheckTaskReceipt(record, task)
				if checkErr != nil {
					return checkErr
				}
			}
		}
		if !confirmed {
			return fault.New(503, "generation_task_unconfirmed", "原执行结果仍未确认；保留原事实，不重新生成")
		}
		raw, marshalErr := json.Marshal(task)
		if marshalErr != nil {
			return marshalErr
		}
		job.Record, err = runner.Store.Complete(query, record.Owner, record.ID, raw)
	}
	if err != nil {
		return err
	}
	if task.Outcome == nil || task.Outcome.Status != "completed" {
		return fault.New(409, "retry_unavailable", "原任务没有已确认的成功原件可恢复")
	}
	if err := fresh(query); err != nil {
		return err
	}
	if err := authorizer.AuthorizeResultRecovery(query, subject, job); err != nil {
		return err
	}
	if err := m.deps.Results.Observe(query, subject, job, task); err != nil {
		return err
	}
	if err := fresh(query); err != nil {
		return err
	}
	handedOff = true
	go func() {
		defer release()
		if err := m.deps.Results.Publish(m.ctx, subject, job, task); err != nil {
			retain, done := context.WithTimeout(context.WithoutCancel(m.ctx), 5*time.Second)
			defer done()
			_ = m.deps.Results.Unconfirmed(retain, job, err)
		}
	}()
	return nil
}
