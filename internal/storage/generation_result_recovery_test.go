package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

func reopenResultBusiness(t *testing.T, s *Projects, r *GenerationResults) {
	t.Helper()
	var seq int
	var name, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(context.Background(), filepath.Dir(filepath.Dir(path)), "visual")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	m := r.Files.(generationresult.Materializer)
	files := m.Originals.(generationresult.AssetOriginals).Store
	refs, err := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", project.ReferencePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	s.db = db
	s.References = refs
	r.Intakes, err = NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
}
func TestGenerationPublicationOutboxFailureRestartsWithoutCopyOrHistoryReplay(t *testing.T) {
	s, r, jobs, tasks, subject, _, core := resultBusinessFixture(t, 1, false)
	ctx := context.Background()
	db := r.Files.(generationresult.Materializer).Repository.(*GenerationResultFileStore).db
	if _, err := db.Exec(`CREATE TRIGGER deny_result_commit BEFORE UPDATE ON asset_reference_intents WHEN NEW.state='committed' BEGIN SELECT RAISE(ABORT,'synthetic delivery unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err == nil {
		t.Fatal("delivery failure became completed")
	}
	state, _, _ := resultState(t, s, jobs[0])
	if state != "processing" || countIntake(t, s, "visual_node_outputs") != 1 {
		t.Fatal("lost business publication")
	}
	var pending sql.NullString
	s.db.QueryRow(`SELECT pending_receipt_id FROM visual_generation_dispatches WHERE task_id=?`, jobs[0].Record.ID).Scan(&pending)
	if !pending.Valid {
		t.Fatal("lost pending original receipt")
	}
	db.Exec(`DROP TRIGGER deny_result_commit`)
	reopenResultBusiness(t, s, r)
	if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err != nil {
		t.Fatal(err)
	}
	state, _, _ = resultState(t, s, jobs[0])
	if state != "completed" || core.calls.Load() != 1 || countIntake(t, s, "visual_node_outputs") != 1 {
		t.Fatal("local recovery repeated physical work")
	}
}
func TestGenerationPublicationUnknownBusinessCommitRetainsPreparedEvidence(t *testing.T) {
	s, r, jobs, tasks, subject, _, core := resultBusinessFixture(t, 1, false)
	if _, err := s.db.Exec(`CREATE TABLE result_parent(id TEXT PRIMARY KEY);CREATE TABLE result_child(id TEXT REFERENCES result_parent(id) DEFERRABLE INITIALLY DEFERRED);CREATE TRIGGER unknown_result AFTER INSERT ON visual_node_outputs BEGIN INSERT INTO result_child(id) VALUES('missing'); END`); err != nil {
		t.Fatal(err)
	}
	err := r.Publish(context.Background(), subject, jobs[0], tasks[0])
	var unknown *sqlite.CommitError
	if !errors.As(err, &unknown) {
		t.Fatal("not commit unknown", err)
	}
	var state string
	if err = s.db.QueryRow(`SELECT state FROM visual_canvas_reference_mutations WHERE request_id=?`, "generation-output-scope-v1-"+jobs[0].Record.ID).Scan(&state); err != nil || state != "prepared" {
		t.Fatal("unknown evidence aborted", state, err)
	}
	if core.calls.Load() != 1 || countIntake(t, s, "visual_node_outputs") != 0 {
		t.Fatal("unexpected business commit")
	}
	job, err := r.Intakes.NativeGenerationJob(context.Background(), "owner", jobs[0].Record.ID)
	if err != nil || !bytes.Contains(job.Record.Envelope.Value, []byte("execution_outcome")) {
		t.Fatal("confirmed receipt lost", err)
	}
}

type lateResultDenial struct {
	GenerationResultFiles
	authority *resultAuthority
}

func (p *lateResultDenial) Materialize(ctx context.Context, token string, r generationresult.Request, fresh func(context.Context) error) (generationresult.Published, error) {
	out, err := p.GenerationResultFiles.Materialize(ctx, token, r, fresh)
	if err == nil {
		p.authority.revokeAt.Store(p.authority.calls.Load() + 1)
	}
	return out, err
}
func TestGenerationPublicationFreshSessionRequiresExactExplicitRecovery(t *testing.T) {
	s, r, jobs, tasks, subject, authority, core := resultBusinessFixture(t, 1, false)
	ctx := context.Background()
	materializer := r.Files
	r.Files = &lateResultDenial{GenerationResultFiles: materializer, authority: authority}
	if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err == nil {
		t.Fatal("late revocation accepted")
	}
	state, _, _ := resultState(t, s, jobs[0])
	if state != "processing" || countIntake(t, s, "visual_node_outputs") != 0 {
		t.Fatal("late denial changed public completion")
	}
	r.Files = materializer
	authority.revokeAt.Store(0)
	authority.acceptNew.Store(true)
	subject.Token = "new-token"
	subject.Actor = intakeActor(t, "new-session")
	if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err == nil {
		t.Fatal("new login impersonated original actor")
	}
	forged := jobs[0]
	forged.Intake.Actor = subject.Actor
	if err := r.Publish(ctx, subject, forged, tasks[0]); err == nil {
		t.Fatal("caller replaced private original actor")
	}
	s.db.Exec(`UPDATE visual_generation_tasks SET status='failed',error_message='local materialization unavailable',completed_at=? WHERE id=?`, stamp(), jobs[0].Record.ID)
	before, _ := jobs[0].Intake.Actor.PrivateJSON()
	if err := r.AuthorizeResultRecovery(ctx, subject, jobs[0]); err != nil {
		t.Fatal(err)
	}
	job, err := r.Intakes.NativeGenerationJob(ctx, "owner", jobs[0].Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := job.Intake.Actor.PrivateJSON()
	if !bytes.Equal(before, after) {
		t.Fatal("original actor overwritten")
	}
	if err = r.Observe(ctx, subject, job, tasks[0]); err != nil {
		t.Fatal(err)
	}
	if err = r.Publish(ctx, subject, job, tasks[0]); err != nil {
		t.Fatal(err)
	}
	state, _, _ = resultState(t, s, job)
	if state != "completed" || core.calls.Load() != 1 {
		t.Fatal("recovery regenerated or failed", state, core.calls.Load())
	}
	var raw string
	s.db.QueryRow(`SELECT retry_assertion FROM visual_generation_dispatches WHERE task_id=?`, job.Record.ID).Scan(&raw)
	var a map[string]json.RawMessage
	json.Unmarshal([]byte(raw), &a)
	if bytes.Contains([]byte(raw), []byte("new-token")) {
		t.Fatal("raw credential stored")
	}
}

func TestGenerationPublicationUnknownReadCannotEraseSavedSuccess(t *testing.T) {
	s, r, jobs, tasks, subject, _, _ := resultBusinessFixture(t, 1, false)
	task := tasks[0]
	task.Outcome = nil
	task.Status = "interrupted"
	task.UpdatedAt = 100
	if err := r.Observe(context.Background(), subject, jobs[0], task); err != nil {
		t.Fatal(err)
	}
	var marker sql.NullString
	s.db.QueryRow(`SELECT result_url FROM visual_generation_tasks WHERE id=?`, jobs[0].Record.ID).Scan(&marker)
	if marker.String != "core:"+tasks[0].ID {
		t.Fatal("unknown read erased saved successful result")
	}
	forged := jobs[0]
	forged.Record.Envelope.Request.Prompt = "forged"
	task.Request = forged.Record.Envelope.Request
	if err := r.Observe(context.Background(), subject, forged, task); err == nil {
		t.Fatal("incoming task checked only against caller-controlled record")
	}
}
func TestGenerationPublicationRecoveryCannotAuthorizeUnknownFailedOrCancelled(t *testing.T) {
	for _, mode := range []string{"unknown", "failed", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			_, r, job, task, subject, _ := generationResultProjectionFixture(t)
			if mode != "unknown" {
				task.Status = mode
				task.Outcome = &protocol.TaskOutcome{Status: "failed", RecordedAt: 2}
				if mode == "cancelled" {
					task.Outcome.Status = "completed"
					task.Outcome.Result = json.RawMessage(`{"resources":[]}`)
				}
				job = saveConfirmedResult(t, r, job, task)
			}
			if err := r.AuthorizeResultRecovery(context.Background(), subject, job); err == nil {
				t.Fatal("not recoverable successful result authorized")
			}
		})
	}
}

func TestGenerationPublicationLinkedInputAndLateUnlinkRetainExactInputSet(t *testing.T) {
	for _, unlink := range []bool{false, true} {
		t.Run(fmt.Sprint(unlink), func(t *testing.T) {
			s, r, jobs, tasks, subject, _, core := resultBusinessFixtureOptions(t, 1, false, true)
			ctx := context.Background()
			db := r.Files.(generationresult.Materializer).Repository.(*GenerationResultFileStore).db
			ids, _ := jobs[0].Intake.Plan.References()
			if len(ids) != 1 {
				t.Fatal("missing selected input")
			}
			if unlink {
				if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE owner_user_id='owner' AND project_id=? AND asset_id=?`, jobs[0].Intake.Plan.Project(), ids[0]); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err != nil {
				t.Fatal(err)
			}
			state, _, _ := resultState(t, s, jobs[0])
			if state != "completed" || core.calls.Load() != 1 || countIntake(t, s, "visual_node_outputs") != 1 {
				t.Fatal("result not completed exactly once", state)
			}
			var pins, sets int
			if err := db.QueryRow(`SELECT count(*) FROM asset_reference_pins WHERE owner_user_id='owner' AND asset_id=?`, ids[0]).Scan(&pins); err != nil || pins != 2 {
				t.Fatal("input set or canvas hold lost", pins, err)
			}
			if err := db.QueryRow(`SELECT count(*) FROM asset_reference_sets WHERE owner_user_id='owner' AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, jobs[0].Intake.Plan.Project()).Scan(&sets); err != nil || sets != 1 {
				t.Fatal("new parallel canvas set", sets, err)
			}
			materializer := r.Files.(generationresult.Materializer)
			files := materializer.Originals.(generationresult.AssetOriginals).Store
			if unlink {
				if _, err := NewGenerationOriginals(s, files).Freeze(ctx, "owner", jobs[0].Intake.Plan.Project(), "new-generation", ids, intakeFresh); err == nil {
					t.Fatal("retained historical input became readable for new generation")
				}
			}
			canvas, err := s.Canvas(ctx, "owner", jobs[0].Intake.Plan.Project())
			if err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{}
			fields["expected_revision"] = canvas.Revision
			fields["nodes"] = json.RawMessage(canvas.Nodes)
			fields["edges"] = json.RawMessage(canvas.Edges)
			fields["categories"] = json.RawMessage(canvas.Categories)
			fields["groups"] = json.RawMessage(canvas.Groups)
			fields["project_card_ids"] = canvas.Cards
			raw, _ := json.Marshal(fields)
			input, err := project.NormalizeInputVersions(raw, canvas)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.PutCanvas(ctx, "owner", canvas.ProjectID, input, intakeFresh); err != nil {
				t.Fatal("ordinary canvas save lost inherited history", err)
			}
			if err := db.QueryRow(`SELECT count(*) FROM asset_reference_pins WHERE owner_user_id='owner' AND asset_id=?`, ids[0]).Scan(&pins); err != nil || pins != 2 {
				t.Fatal("ordinary save dropped input history", pins, err)
			}

		})
	}
}
