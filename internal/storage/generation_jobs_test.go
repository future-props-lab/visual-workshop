package storage

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

func generationJobFixture(t *testing.T) (*Projects, *GenerationIntakes, generation.Job) {
	t.Helper()
	s, repo, plan, batch := intakeFixture(t, 1, false)
	actor := intakeActor(t, "session")
	if _, _, err := repo.Start(context.Background(), "request", plan, actor, batch, intakeFresh); err != nil {
		t.Fatal(err)
	}
	admission, err := repo.CommitPrepared(context.Background(), plan, map[string]protocol.Resource{}, batch, intakeFresh)
	if err != nil || len(admission.Permits) != 1 {
		t.Fatal(err)
	}
	job, err := repo.NativeGenerationJob(context.Background(), "owner", admission.Records[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return s, repo, job
}
func TestNativeGenerationJobReadBindsPlanActorAndExactCommonRecord(t *testing.T) {
	s, repo, job := generationJobFixture(t)
	if job.Record.ID == "" || job.Intake.State != "active" {
		t.Fatal("missing job binding")
	}
	if _, err := json.Marshal(job); err == nil {
		t.Fatal("private job exposed")
	}
	if repo.DispatchStore() != repo.dispatch || repo.DispatchStore() != repo.DispatchStore() {
		t.Fatal("changed attached dispatch")
	}
	if _, err := repo.NativeGenerationJob(context.Background(), "other", job.Record.ID); err == nil {
		t.Fatal("foreign job read")
	}
	var state string
	s.db.QueryRow(`SELECT status FROM visual_generation_tasks WHERE id=?`, job.Record.ID).Scan(&state)
	if state != "queued" {
		t.Fatal("read claimed source task")
	}
	if _, err := repo.MarkGenerationIssuing(context.Background(), job, intakeActor(t, "other-session")); err == nil {
		t.Fatal("new actor substituted")
	}
	marked, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor)
	if err != nil || marked.Record.ID != job.Record.ID {
		t.Fatal(err)
	}
	var revision int
	if err := s.db.QueryRow(`SELECT status,revision FROM visual_generation_tasks WHERE id=?`, job.Record.ID).Scan(&state, &revision); err != nil || state != "submitting" || revision != 1 {
		t.Fatal(state, revision, err)
	}
	if _, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor); err == nil {
		t.Fatal("issued twice")
	}
	record, err := repo.DispatchStore().Get(context.Background(), "owner", job.Record.ID)
	if err != nil || record.Status != "prepared" || record.TaskID != "" {
		t.Fatal("projection performed Core IO", record.Status, err)
	}
}
func TestNativeGenerationJobRejectsChangedRecordBusinessAndOldRows(t *testing.T) {
	for _, field := range []string{"record", "payload", "revision", "plan", "scope"} {
		t.Run(field, func(t *testing.T) {
			s, repo, job := generationJobFixture(t)
			var err error
			switch field {
			case "record":
				_, err = s.db.Exec(`UPDATE dispatch SET result=json_set(result,'$.request.prompt','changed') WHERE id=?`, job.Record.ID)
			case "payload":
				_, err = s.db.Exec(`UPDATE visual_generation_tasks SET request_payload=json_set(request_payload,'$.prompt','changed') WHERE id=?`, job.Record.ID)
			case "revision":
				_, err = s.db.Exec(`UPDATE visual_generation_tasks SET input_revision=json_set(input_revision,'$.submitted_prompt','changed') WHERE id=?`, job.Record.ID)
			case "plan":
				other := intakePlan(t, s, job.Intake.Plan.Project(), 1, false, true)
				if _, _, err := repo.Start(context.Background(), "other-plan", other, job.Intake.Actor, nil, intakeFresh); err != nil {
					t.Fatal(err)
				}
				if _, err := s.db.Exec(`UPDATE visual_generation_decisions SET state='active' WHERE id=?`, other.ID()); err != nil {
					t.Fatal(err)
				}
				_, err = s.db.Exec(`UPDATE visual_generation_dispatches SET plan_id=? WHERE task_id=?`, other.ID(), job.Record.ID)
			case "scope":
				_, err = s.db.Exec(`UPDATE dispatch SET result=json_set(result,'$.request.session_id','other') WHERE id=?`, job.Record.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repo.NativeGenerationJob(context.Background(), "owner", job.Record.ID); err == nil {
				t.Fatal("changed binding accepted")
			}
			if _, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor); err == nil {
				t.Fatal("changed binding issued")
			}
		})
	}
	s, repo, job := generationJobFixture(t)
	if _, err := s.db.Exec(`DELETE FROM visual_native_generation_intakes WHERE id=?`, job.Intake.Plan.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.NativeGenerationJob(context.Background(), "owner", job.Record.ID); err == nil {
		t.Fatal("legacy source task adopted")
	}
}
func TestNativeGenerationIssuingRefusesPriorFactsAndNonQueuedDecision(t *testing.T) {
	for _, statement := range []string{`status='submitting',revision=1`, `status='pending'`, `status='cancelled'`, `revision=1`, `provider_task_id='old'`, `progress=1`, `error_message='unknown'`, `execution_info='{}'`, `result_url='https://private.invalid/result'`, `result_asset_id='old'`, `submitted_at='2026-01-01'`, `completed_at='2026-01-01'`} {
		t.Run(strings.Split(statement, "=")[0]+statement, func(t *testing.T) {
			s, repo, job := generationJobFixture(t)
			if _, err := s.db.Exec(`UPDATE visual_generation_tasks SET `+statement+` WHERE id=?`, job.Record.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor); err == nil {
				t.Fatal("old execution observation reissued")
			}
		})
	}
}
func TestNativeGenerationIssuingSQLIgnoreAndRewriteAreNotAcknowledged(t *testing.T) {
	for _, after := range []bool{false, true} {
		name := "ignore"
		if after {
			name = "rewrite"
		}
		t.Run(name, func(t *testing.T) {
			s, repo, job := generationJobFixture(t)
			statement := `CREATE TRIGGER issue_fault BEFORE UPDATE ON visual_generation_tasks WHEN NEW.status='submitting' BEGIN SELECT RAISE(IGNORE); END`
			if after {
				statement = `CREATE TRIGGER issue_fault AFTER UPDATE ON visual_generation_tasks WHEN NEW.status='submitting' BEGIN UPDATE visual_generation_tasks SET provider_task_id='unexpected' WHERE id=NEW.id; END`
			}
			if _, err := s.db.Exec(statement); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor); err == nil {
				t.Fatal("false SQL ack")
			}
			var state string
			var revision int
			if err := s.db.QueryRow(`SELECT status,revision FROM visual_generation_tasks WHERE id=?`, job.Record.ID).Scan(&state, &revision); err != nil || state != "queued" || revision != 0 {
				t.Fatal("partial issue transaction", state, revision, err)
			}
		})
	}
}
func TestNativeGenerationIssuingConcurrentCASHasSingleWinner(t *testing.T) {
	_, repo, job := generationJobFixture(t)
	var group sync.WaitGroup
	var winners atomic.Int32
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			if _, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor); err == nil {
				winners.Add(1)
			}
		}()
	}
	group.Wait()
	if winners.Load() != 1 {
		t.Fatal(winners.Load())
	}
}
