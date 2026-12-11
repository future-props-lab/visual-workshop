package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

// Only Core's external responses and the final consumer are synthetic. Intake,
// originals, authorization refresh, business SQL and dispatch permits are real.
// This consumer checks the confirmed receipt; it does NOT publish any asset.
type managerCore struct {
	*intakeExternal
	mu                             sync.Mutex
	task                           protocol.Task
	submits, finds, polls, cancels atomic.Int32
	revoked                        atomic.Bool
	submitEntered                  chan struct{}
	submitRelease                  <-chan struct{}
	loseAck, absent                bool
	outcome                        *protocol.TaskOutcome
	status                         string
	afterTask                      func()
}

func (c *managerCore) Introspect(ctx context.Context, token string) (client.Session, error) {
	s, e := c.intakeExternal.Introspect(ctx, token)
	if c.revoked.Load() {
		s.ID = "replacement-session"
	}
	return s, e
}
func (c *managerCore) PutResource(context.Context, string, string, string, []byte) (protocol.Resource, error) {
	return protocol.Resource{}, errors.New("unexpected duplicate upload")
}
func (c *managerCore) Submit(ctx context.Context, _ string, q protocol.Execution) (protocol.Task, error) {
	c.submits.Add(1)
	if c.submitEntered != nil {
		select {
		case c.submitEntered <- struct{}{}:
		default:
		}
	}
	if c.submitRelease != nil {
		select {
		case <-c.submitRelease:
		case <-ctx.Done():
			return protocol.Task{}, ctx.Err()
		}
	}
	if e := q.Normalize(); e != nil {
		return protocol.Task{}, e
	}
	task := protocol.Task{ID: "synthetic-core-task", Request: q, Status: c.status, Outcome: c.outcome}
	c.mu.Lock()
	c.task = task
	c.mu.Unlock()
	if c.loseAck {
		return protocol.Task{}, errors.New("synthetic lost submission acknowledgement")
	}
	return task, ctx.Err()
}
func (c *managerCore) FindTask(ctx context.Context, _ string, project, id string) (*protocol.Task, error) {
	c.finds.Add(1)
	c.mu.Lock()
	task := c.task
	c.mu.Unlock()
	if c.absent {
		return nil, ctx.Err()
	}
	if task.Request.SessionID != project || task.Request.RequestID != id {
		return nil, errors.New("wrong original scope")
	}
	return &task, ctx.Err()
}
func (c *managerCore) Task(ctx context.Context, _ string, id string) (protocol.Task, error) {
	c.polls.Add(1)
	c.mu.Lock()
	task := c.task
	c.mu.Unlock()
	if task.ID != id {
		return protocol.Task{}, errors.New("wrong task")
	}
	if c.afterTask != nil {
		c.afterTask()
	}
	return task, ctx.Err()
}
func (c *managerCore) CancelTask(context.Context, string, string) (protocol.Task, error) {
	c.cancels.Add(1)
	return protocol.Task{}, errors.New("manager must not cancel Core")
}

type managerEvent struct {
	kind string
	job  generation.Job
	task protocol.Task
	err  error
}
type managerConsumer struct {
	repo   *GenerationIntakes
	events chan managerEvent
}

func (c *managerConsumer) Observe(ctx context.Context, _ generationrun.Subject, j generation.Job, task protocol.Task) error {
	if _, e := generation.CheckTaskReceipt(j.Record, task); e != nil {
		return e
	}
	c.events <- managerEvent{kind: "observe", job: j, task: task}
	return nil
}
func (c *managerConsumer) Publish(ctx context.Context, _ generationrun.Subject, j generation.Job, task protocol.Task) error {
	confirmed, e := generation.CheckTaskReceipt(j.Record, task)
	if e != nil || !confirmed {
		return errors.New("consumer received no acknowledged outcome")
	}
	stored, e := c.repo.DispatchStore().Get(ctx, j.Record.Owner, j.Record.ID)
	if e != nil {
		return e
	}
	var actual protocol.Task
	if stored.Status != "completed" || json.Unmarshal(stored.Envelope.Value, &actual) != nil || actual.ID != task.ID || actual.Outcome == nil {
		return errors.New("delivery preceded durable Core confirmation")
	}
	c.events <- managerEvent{kind: "publish", job: j, task: task}
	return nil
}
func (c *managerConsumer) Unconfirmed(_ context.Context, j generation.Job, e error) error {
	c.events <- managerEvent{kind: "unconfirmed", job: j, err: e}
	return nil
}
func managerWait(t *testing.T, c *managerConsumer, kind string) managerEvent {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-c.events:
			if event.kind == kind {
				return event
			}
			if event.kind == "unconfirmed" {
				t.Fatalf("unexpected unconfirmed before %s: %v (job=%q)", kind, event.err, event.job.Record.ID)
			}
		case <-deadline.C:
			t.Fatalf("no %s event", kind)
			return managerEvent{}
		}
	}
}
func managerClosed(t *testing.T, m *generationrun.Manager) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- m.Close() }()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manager Close deadlocked")
	}
}

type managerSetup struct {
	manager   *generationrun.Manager
	core      *managerCore
	consumer  *managerConsumer
	repo      *GenerationIntakes
	admission generation.Admission
	subject   generationrun.Subject
	projects  *Projects
}

func newManagerFixture(t *testing.T, configure func(*managerCore), wrap func(*GenerationIntakes) generationrun.JobRepository) managerSetup {
	t.Helper()
	service, projects, external, in, _ := generationUseCase(t)
	// Intake runs under an HTTP lifetime; the Manager receives only service life.
	requestCtx, cancelHTTP := context.WithCancel(context.Background())
	subject := generationSubject(t)
	admission, e := service.Create(requestCtx, subject, "manager-request", in.Project, generationRunRequest(in), nil)
	if e != nil {
		t.Fatal(e)
	}
	cancelHTTP()
	repo := service.Store.(*GenerationIntakes)
	core := &managerCore{intakeExternal: external, status: "completed", outcome: &protocol.TaskOutcome{Status: "completed", Result: json.RawMessage(`{"resources":[]}`), RecordedAt: 1}, submitEntered: make(chan struct{}, 1)}
	if configure != nil {
		configure(core)
	}
	host, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: core, SessionSecret: []byte(strings.Repeat("s", 32))})
	if e != nil {
		t.Fatal(e)
	}
	consumer := &managerConsumer{repo: repo, events: make(chan managerEvent, 32)}
	var jobs generationrun.JobRepository = repo
	if wrap != nil {
		jobs = wrap(repo)
	}
	m, e := generationrun.NewManager(context.Background(), generationrun.ManagerDependencies{Store: jobs, Core: core, Jobs: host.BackgroundJobs(), Originals: service.Originals, Results: consumer})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { managerClosed(t, m) })
	return managerSetup{m, core, consumer, repo, admission, subject, projects}
}
func TestGenerationManagerEightConcurrentEnqueuesSubmitOnceAfterHTTPDisconnect(t *testing.T) {
	release := make(chan struct{})
	s := newManagerFixture(t, func(c *managerCore) { c.submitRelease = release }, nil)
	var wg sync.WaitGroup
	var starts atomic.Int32
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, e := s.manager.Enqueue(s.subject, s.admission)
			starts.Add(int32(n))
			errs <- e
		}()
	}
	wg.Wait()
	for range 8 {
		if e := <-errs; e != nil {
			t.Fatal(e)
		}
	}
	select {
	case <-s.core.submitEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("no submission")
	}
	if starts.Load() != 1 || s.core.submits.Load() != 1 {
		t.Fatal("duplicate admission", starts.Load(), s.core.submits.Load())
	}
	close(release)
	managerWait(t, s.consumer, "publish")
	managerClosed(t, s.manager)
	if s.core.submits.Load() != 1 || s.core.cancels.Load() != 0 {
		t.Fatal("disconnect replayed/cancelled Core")
	}
	// The test consumer deliberately leaves business delivery untouched.
	var status string
	if e := s.projects.db.QueryRow(`SELECT status FROM visual_generation_tasks WHERE id=?`, s.admission.Records[0].ID).Scan(&status); e != nil || status != "submitting" {
		t.Fatal("synthetic consumer fabricated business publication", status, e)
	}
}
func TestGenerationManagerLostSubmitAckOnlyFindsOriginalTask(t *testing.T) {
	for _, absent := range []bool{false, true} {
		t.Run(fmt.Sprint(absent), func(t *testing.T) {
			s := newManagerFixture(t, func(c *managerCore) { c.loseAck = true; c.absent = absent }, nil)
			if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
				t.Fatal(e)
			}
			if absent {
				event := managerWait(t, s.consumer, "unconfirmed")
				if event.job.Record.ID != s.admission.Records[0].ID {
					t.Fatal("lost original job")
				}
			} else {
				managerWait(t, s.consumer, "publish")
			}
			managerClosed(t, s.manager)
			if s.core.submits.Load() != 1 || s.core.finds.Load() != 1 || s.core.cancels.Load() != 0 {
				t.Fatal("unknown submission replayed", s.core.submits.Load(), s.core.finds.Load())
			}
			replay, e := s.repo.Observe(context.Background(), s.subject.Owner, "manager-request")
			if e != nil {
				t.Fatal(e)
			}
			if len(replay.Permits) != 0 {
				t.Fatal("replay minted authority")
			}
			if n, e := s.manager.Enqueue(s.subject, replay); e != nil || n != 0 {
				t.Fatal("replay dispatched", n, e)
			}
		})
	}
}
func TestGenerationManagerNilOutcomeNeverCompletesAndCloseNeverCancelsCore(t *testing.T) {
	for _, status := range []string{"completed", "cancelled", "interrupted", "failed"} {
		t.Run(status, func(t *testing.T) {
			s := newManagerFixture(t, func(c *managerCore) { c.status = status; c.outcome = nil }, nil)
			if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
				t.Fatal(e)
			}
			managerWait(t, s.consumer, "observe")
			managerClosed(t, s.manager)
			record, e := s.repo.DispatchStore().Get(context.Background(), s.subject.Owner, s.admission.Records[0].ID)
			if e != nil || record.Status != "bound" || len(record.Envelope.Value) > 0 && string(record.Envelope.Value) != "null" {
				t.Fatal("nil outcome became completion", record.Status, e)
			}
			if s.core.cancels.Load() != 0 || s.core.submits.Load() != 1 {
				t.Fatal("Close cancelled or replayed Core")
			}
			for len(s.consumer.events) > 0 {
				if event := <-s.consumer.events; event.kind == "publish" {
					t.Fatal("nil outcome published")
				}
			}
		})
	}
}
func TestGenerationManagerChangedOriginalActorBeforeDispatchIsRejected(t *testing.T) {
	for _, kind := range []string{"subject", "refresh"} {
		t.Run(kind, func(t *testing.T) {
			s := newManagerFixture(t, nil, nil)
			if kind == "subject" {
				s.subject.Actor = intakeActor(t, "replacement-session")
			} else {
				s.core.revoked.Store(true)
			}
			if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
				t.Fatal(e)
			}
			event := managerWait(t, s.consumer, "unconfirmed")
			if event.job.Record.ID != s.admission.Records[0].ID {
				t.Fatal("authorization failure lost job")
			}
			managerClosed(t, s.manager)
			if s.core.submits.Load() != 0 || s.core.cancels.Load() != 0 {
				t.Fatal("changed actor dispatched")
			}
			record, e := s.repo.DispatchStore().Get(context.Background(), s.subject.Owner, s.admission.Records[0].ID)
			if e != nil || record.Status != "prepared" {
				t.Fatal("changed actor advanced dispatch", e)
			}
		})
	}
}
func TestGenerationManagerLateActorChangeRetainsConfirmedReceiptWithoutPublishing(t *testing.T) {
	s := newManagerFixture(t, func(c *managerCore) { c.afterTask = func() { c.revoked.Store(true) } }, nil)
	if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
		t.Fatal(e)
	}
	event := managerWait(t, s.consumer, "unconfirmed")
	if event.job.Record.ID != s.admission.Records[0].ID {
		t.Fatal("late actor change lost job")
	}
	managerClosed(t, s.manager)
	record, e := s.repo.DispatchStore().Get(context.Background(), s.subject.Owner, s.admission.Records[0].ID)
	if e != nil || record.Status != "completed" {
		t.Fatal("true confirmation discarded", record.Status, e)
	}
	if s.core.submits.Load() != 1 || s.core.cancels.Load() != 0 {
		t.Fatal("late actor change replayed/cancelled")
	}
	for len(s.consumer.events) > 0 {
		if event := <-s.consumer.events; event.kind == "publish" {
			t.Fatal("late revoked actor published")
		}
	}
}

type managerIssuingFailure struct{ *GenerationIntakes }

func (s managerIssuingFailure) MarkGenerationIssuing(context.Context, generation.Job, apphost.BackgroundJobAuthorization) (generation.Job, error) {
	return generation.Job{}, errors.New("synthetic lost local issuing confirmation")
}
func TestGenerationManagerIssuingFailureRetainsOriginalJobBinding(t *testing.T) {
	s := newManagerFixture(t, nil, func(r *GenerationIntakes) generationrun.JobRepository { return managerIssuingFailure{r} })
	if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
		t.Fatal(e)
	}
	event := managerWait(t, s.consumer, "unconfirmed")
	managerClosed(t, s.manager)
	if event.job.Record.Owner != s.subject.Owner || event.job.Record.ID != s.admission.Records[0].ID || event.job.Intake.Plan.ID() == "" {
		t.Fatal("issuing failure lost trusted original job binding")
	}
	if s.core.submits.Load() != 0 {
		t.Fatal("failed local issue submitted Core")
	}
}

var _ dispatch.Core = (*managerCore)(nil)

func TestGenerationManagerCloseJoinsBlockedSubmitWithoutCoreCancellation(t *testing.T) {
	never := make(chan struct{})
	s := newManagerFixture(t, func(c *managerCore) { c.submitRelease = never }, nil)
	if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
		t.Fatal(e)
	}
	select {
	case <-s.core.submitEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("no in-flight submit")
	}
	managerClosed(t, s.manager)
	event := managerWait(t, s.consumer, "unconfirmed")
	if event.job.Record.ID != s.admission.Records[0].ID {
		t.Fatal("close discarded original job")
	}
	if s.core.submits.Load() != 1 || s.core.cancels.Load() != 0 {
		t.Fatal("close replayed/cancelled Core")
	}
	record, e := s.repo.DispatchStore().Get(context.Background(), s.subject.Owner, s.admission.Records[0].ID)
	if e != nil || record.Status != "sending" {
		t.Fatal("unknown submit was downgraded", record.Status, e)
	}
	if n, e := s.manager.Enqueue(s.subject, s.admission); e == nil || n != 0 {
		t.Fatal("closed manager started work")
	}
}

type managerMarkHook struct {
	*GenerationIntakes
	after func()
}

func (s managerMarkHook) MarkGenerationIssuing(ctx context.Context, j generation.Job, a apphost.BackgroundJobAuthorization) (generation.Job, error) {
	marked, e := s.GenerationIntakes.MarkGenerationIssuing(ctx, j, a)
	if e == nil {
		s.after()
	}
	return marked, e
}
func TestGenerationManagerActorChangedAfterLocalIssueCannotReachCoreSubmit(t *testing.T) {
	var core *managerCore
	s := newManagerFixture(t, func(c *managerCore) { core = c }, func(r *GenerationIntakes) generationrun.JobRepository {
		return managerMarkHook{r, func() { core.revoked.Store(true) }}
	})
	if _, e := s.manager.Enqueue(s.subject, s.admission); e != nil {
		t.Fatal(e)
	}
	event := managerWait(t, s.consumer, "unconfirmed")
	managerClosed(t, s.manager)
	if event.job.Record.ID != s.admission.Records[0].ID {
		t.Fatal("late revocation lost original job")
	}
	if s.core.submits.Load() != 0 || s.core.finds.Load() != 0 || s.core.cancels.Load() != 0 {
		t.Fatal("revoked actor reached Core IO")
	}
}
