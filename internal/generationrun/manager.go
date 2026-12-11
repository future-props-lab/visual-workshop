package generationrun

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

type JobRepository interface {
	NativeGenerationJob(context.Context, string, string) (generation.Job, error)
	MarkGenerationIssuing(context.Context, generation.Job, apphost.BackgroundJobAuthorization) (generation.Job, error)
	DispatchStore() *dispatch.Store
}

// ResultDelivery owns durable business projection and original publication.
// Observe cannot infer an outcome from status alone. Unconfirmed retains the
// task and partial facts; it must never turn a network error into known failure.
type ResultDelivery interface {
	Observe(context.Context, Subject, generation.Job, protocol.Task) error
	Publish(context.Context, Subject, generation.Job, protocol.Task) error
	Unconfirmed(context.Context, generation.Job, error) error
}

type ManagerDependencies struct {
	Store     JobRepository
	Core      dispatch.Core
	Jobs      *apphost.BackgroundJobs
	Originals Originals
	Results   ResultDelivery
}
type Manager struct {
	deps   ManagerDependencies
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	closed bool
	active map[string]bool
	wg     sync.WaitGroup
}

// NewManager receives the provider's private service context, never an HTTP
// request context. It opens no queue and does not resume persisted prepared rows.
func NewManager(parent context.Context, d ManagerDependencies) (*Manager, error) {
	if parent == nil || d.Store == nil || d.Store.DispatchStore() == nil || d.Core == nil || d.Jobs == nil || d.Originals == nil || d.Results == nil {
		return nil, unavailable()
	}
	ctx, cancel := context.WithCancel(parent)
	return &Manager{deps: d, ctx: ctx, cancel: cancel, active: map[string]bool{}}, nil
}

// Enqueue consumes only this admission's opaque permits. A replay with records
// but no permits is observation-only. Caller disconnect does not cancel work.
func (m *Manager) Enqueue(subject Subject, admission generation.Admission) (int, error) {
	if m == nil {
		return 0, unavailable()
	}
	if len(admission.Permits) == 0 {
		return 0, nil
	}
	if len(admission.Records) != len(admission.Permits) || subject.Owner == "" || !subject.Actor.MatchesIdentity(subject.Owner, m.deps.Core.ApplicationID()) {
		return 0, conflict()
	}
	for i, r := range admission.Records {
		if r.Owner != subject.Owner || r.ID == "" || admission.Permits[i] == nil {
			return 0, conflict()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.ctx.Err() != nil {
		return 0, fault.New(409, "generation_service_stopping", "生成服务正在停止；原任务保留，不重新领取")
	}
	started := 0
	for index, record := range admission.Records {
		key := subject.Owner + "\x00" + record.ID
		if m.active[key] {
			continue
		}
		m.active[key] = true
		started++
		permit := admission.Permits[index]
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer func() { m.mu.Lock(); delete(m.active, key); m.mu.Unlock() }()
			m.run(subject, record.ID, permit)
		}()
	}
	return started, nil
}

func (m *Manager) Ready(ctx context.Context) error {
	if m == nil {
		return unavailable()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.ctx.Err() != nil {
		return fault.New(409, "generation_service_stopping", "生成服务正在停止；原任务保留，不重新领取")
	}
	return nil
}

func (m *Manager) run(subject Subject, id string, permit *dispatch.IssuePermit) {
	job, err := m.deps.Store.NativeGenerationJob(m.ctx, subject.Owner, id)
	if err != nil {
		return
	}
	report := func(err error) {
		if err == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(m.ctx), 5*time.Second)
		defer cancel()
		_ = m.deps.Results.Unconfirmed(ctx, job, err)
	}
	want, err := job.Intake.Actor.PrivateJSON()
	if err != nil {
		report(err)
		return
	}
	got, err := subject.Actor.PrivateJSON()
	if err != nil || string(want) != string(got) {
		report(conflict())
		return
	}
	fresh := func(ctx context.Context) error { return subject.Actor.Refresh(ctx, m.deps.Jobs, subject.Token) }
	if err := fresh(m.ctx); err != nil {
		report(err)
		return
	}
	if err := m.deps.Originals.CheckFrozen(m.ctx, job.Intake.Plan, fresh); err != nil {
		report(err)
		return
	}
	marked, err := m.deps.Store.MarkGenerationIssuing(m.ctx, job, subject.Actor)
	if err != nil {
		report(err)
		return
	}
	job = marked
	guard := guardedCore{Core: m.deps.Core, fresh: fresh, beforeSubmit: func(ctx context.Context) error { return m.deps.Originals.CheckFrozen(ctx, job.Intake.Plan, fresh) }}
	runner := dispatch.Runner{Store: m.deps.Store.DispatchStore(), Core: guard}
	record, err := runner.StartOwned(m.ctx, subject.Token, permit, nil)
	if err != nil {
		// Observation only: this never obtains a new permit or reissues Submit.
		record, err = runner.Reconcile(m.ctx, subject.Token, subject.Owner, id)
	}
	if err != nil {
		report(err)
		return
	}
	if record.TaskID == "" {
		report(fault.New(503, "generation_task_unconfirmed", "原Core任务尚未确认；不自动重复提交"))
		return
	}
	job.Record = record
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		task, err := guard.Task(m.ctx, subject.Token, record.TaskID)
		if err != nil {
			report(err)
			return
		}
		confirmed, err := generation.CheckTaskReceipt(record, task)
		if err != nil {
			report(err)
			return
		}
		if confirmed {
			// Save the confirmed public Core receipt before touching application
			// files or outputs. A restart can read it without rerunning the model.
			raw, err := json.Marshal(task)
			if err != nil {
				report(err)
				return
			}
			record, err = runner.Store.Complete(m.ctx, record.Owner, record.ID, raw)
			if err != nil {
				report(err)
				return
			}
			job.Record = record
		}
		if err := m.deps.Results.Observe(m.ctx, subject, job, task); err != nil {
			report(err)
			return
		}
		if confirmed {
			if err := fresh(m.ctx); err != nil {
				report(err)
				return
			}
			if err := m.deps.Results.Publish(m.ctx, subject, job, task); err != nil {
				report(err)
			}
			return
		}
		select {
		case <-m.ctx.Done():
			report(m.ctx.Err())
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.cancel()
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.wg.Wait()
	return nil
}

// guardedCore prevents an unrelated caller from bypassing the original actor.
// Post-call results are retained privately before publication authorization.
type guardedCore struct {
	Core                dispatch.Core
	fresh, beforeSubmit func(context.Context) error
}

func (g guardedCore) ApplicationID() string { return g.Core.ApplicationID() }
func (g guardedCore) PutResource(context.Context, string, string, string, []byte) (protocol.Resource, error) {
	return protocol.Resource{}, errors.New("generation originals must use the scoped upload component")
}
func (g guardedCore) FindResource(ctx context.Context, s, n, m, h string, b int64) (*protocol.Resource, error) {
	if err := g.fresh(ctx); err != nil {
		return nil, err
	}
	return g.Core.FindResource(ctx, s, n, m, h, b)
}
func (g guardedCore) Submit(ctx context.Context, s string, q protocol.Execution) (protocol.Task, error) {
	if g.beforeSubmit == nil {
		return protocol.Task{}, fault.New(409, "generation_observation_only", "结果核对不会创建新的模型执行")
	}
	if err := g.fresh(ctx); err != nil {
		return protocol.Task{}, err
	}
	if err := g.beforeSubmit(ctx); err != nil {
		return protocol.Task{}, err
	}
	return g.Core.Submit(ctx, s, q)
}
func (g guardedCore) FindTask(ctx context.Context, s, p, id string) (*protocol.Task, error) {
	if err := g.fresh(ctx); err != nil {
		return nil, err
	}
	return g.Core.FindTask(ctx, s, p, id)
}
func (g guardedCore) Task(ctx context.Context, s, id string) (protocol.Task, error) {
	if err := g.fresh(ctx); err != nil {
		return protocol.Task{}, err
	}
	return g.Core.Task(ctx, s, id)
}
func (g guardedCore) CancelTask(ctx context.Context, s, id string) (protocol.Task, error) {
	if err := g.fresh(ctx); err != nil {
		return protocol.Task{}, err
	}
	return g.Core.CancelTask(ctx, s, id)
}
