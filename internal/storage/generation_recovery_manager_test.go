package storage

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type recoveryOnlyCore struct {
	dispatch.Core
	task                  protocol.Task
	missing               bool
	polls, finds, submits atomic.Int32
}

func (*recoveryOnlyCore) ApplicationID() string { return "dsh-visual-workshop" }
func (c *recoveryOnlyCore) Task(ctx context.Context, _, _ string) (protocol.Task, error) {
	c.polls.Add(1)
	return c.task, ctx.Err()
}
func (c *recoveryOnlyCore) FindTask(ctx context.Context, _, _, _ string) (*protocol.Task, error) {
	c.finds.Add(1)
	if c.missing {
		return nil, ctx.Err()
	}
	copy := c.task
	return &copy, ctx.Err()
}
func (c *recoveryOnlyCore) Submit(context.Context, string, protocol.Execution) (protocol.Task, error) {
	c.submits.Add(1)
	panic("result recovery must not Submit")
}

type recoveryOriginals struct{ generationrun.Originals }

func TestRecoveryManagerReusesStoredOutcomeAndCurrentSessionWithoutModelOrOriginalRead(t *testing.T) {
	s, results, jobs, tasks, subject, authority, core := resultBusinessFixture(t, 1, false)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TRIGGER fail_history BEFORE INSERT ON visual_node_outputs BEGIN SELECT RAISE(ABORT,'known rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if err := results.Publish(ctx, subject, jobs[0], tasks[0]); err == nil {
		t.Fatal("rollback fixture did not fail")
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_history`); err != nil {
		t.Fatal(err)
	}
	if core.calls.Load() != 1 {
		t.Fatal("expected one confirmed original publication")
	}
	authority.acceptNew.Store(true)
	subject.Token = "new-token"
	subject.Actor = intakeActor(t, "new-session")
	network := &recoveryOnlyCore{}
	m, err := generationrun.NewManager(ctx, generationrun.ManagerDependencies{Store: results.Intakes, Core: network, Jobs: results.Jobs, Originals: recoveryOriginals{}, Results: results})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	before, _ := jobs[0].Intake.Actor.PrivateJSON()
	if err := m.Recover(ctx, subject, jobs[0].Record.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, _, _ := resultState(t, s, jobs[0])
		if state == "completed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stored result did not finish publication", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if network.polls.Load() != 0 || network.finds.Load() != 0 || network.submits.Load() != 0 || core.calls.Load() != 1 {
		t.Fatal("known result recovery performed extra model/resource IO")
	}
	job, err := results.Intakes.NativeGenerationJob(ctx, "owner", jobs[0].Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := job.Intake.Actor.PrivateJSON()
	if string(before) != string(after) {
		t.Fatal("recovery replaced original actor")
	}
}

func TestRecoveryManagerRetainsUnknownAndNeverCreatesTaskOrRecoveryGrant(t *testing.T) {
	for _, sending := range []bool{false, true} {
		s, results, job, task, subject, _ := generationResultProjectionFixture(t)
		network := &recoveryOnlyCore{task: task, missing: sending}
		if sending {
			if _, err := s.db.Exec(`UPDATE dispatch SET status='sending',task_id=NULL WHERE id=?`, job.Record.ID); err != nil {
				t.Fatal(err)
			}
		}
		m, err := generationrun.NewManager(context.Background(), generationrun.ManagerDependencies{Store: results.Intakes, Core: network, Jobs: results.Jobs, Originals: recoveryOriginals{}, Results: results})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Recover(context.Background(), subject, job.Record.ID); err == nil {
			t.Fatal("unknown outcome reported recoverable success")
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		var assertion *string
		if err := s.db.QueryRow(`SELECT retry_assertion FROM visual_generation_dispatches WHERE task_id=?`, job.Record.ID).Scan(&assertion); err != nil || assertion != nil {
			t.Fatal("unknown result gained recovery permission", err)
		}
		if network.submits.Load() != 0 {
			t.Fatal("unknown request replayed")
		}
		actual, err := results.Intakes.DispatchStore().Get(context.Background(), "owner", job.Record.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(actual.Envelope.Value) > 0 && json.Valid(actual.Envelope.Value) && string(actual.Envelope.Value) != "null" {
			t.Fatal("unknown result fabricated a confirmed receipt")
		}
	}
}
