package storage

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type resultAuthority struct {
	apphost.Authority
	calls     atomic.Int32
	revokeAt  atomic.Int32
	acceptNew atomic.Bool
}

func (*resultAuthority) ApplicationID() string { return "dsh-visual-workshop" }
func (a *resultAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	n := a.calls.Add(1)
	if token != "private-token" && !(token == "new-token" && a.acceptNew.Load()) || a.revokeAt.Load() > 0 && n >= a.revokeAt.Load() {
		return client.Session{}, errors.New("revoked private-token")
	}
	id := "session"
	if token == "new-token" {
		id = "new-session"
	}
	return client.Session{ID: id, Kind: "browser", Audience: "dsh-visual-workshop", Expires: time.Now().Unix() + 3600, Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, ctx.Err()
}
func generationResultProjectionFixture(t *testing.T) (*Projects, *GenerationResults, generation.Job, protocol.Task, generationrun.Subject, *resultAuthority) {
	t.Helper()
	s, repo, job := generationJobFixture(t)
	marked, err := repo.MarkGenerationIssuing(context.Background(), job, job.Intake.Actor)
	if err != nil {
		t.Fatal(err)
	}
	record, err := repo.DispatchStore().BeginSubmit(context.Background(), "owner", job.Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	task := protocol.Task{ID: "core-task", Request: record.Envelope.Request, Status: "pending", Progress: 20, CreatedAt: 1, UpdatedAt: 1}
	record, err = repo.DispatchStore().BindTask(context.Background(), "owner", record.ID, task)
	if err != nil {
		t.Fatal(err)
	}
	marked.Record = record
	authority := &resultAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	return s, &GenerationResults{Intakes: repo, Jobs: host.BackgroundJobs()}, marked, task, generationrun.Subject{Owner: "owner", Token: "private-token", Actor: job.Intake.Actor}, authority
}
func resultState(t *testing.T, s *Projects, job generation.Job) (string, int64, string) {
	t.Helper()
	var state string
	var rev int64
	var msg *string
	if err := s.db.QueryRow(`SELECT status,revision,error_message FROM visual_generation_tasks WHERE id=?`, job.Record.ID).Scan(&state, &rev, &msg); err != nil {
		t.Fatal(err)
	}
	text := ""
	if msg != nil {
		text = *msg
	}
	return state, rev, text
}
func saveConfirmedResult(t *testing.T, r *GenerationResults, job generation.Job, task protocol.Task) generation.Job {
	t.Helper()
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	record, err := r.Intakes.DispatchStore().Complete(context.Background(), job.Record.Owner, job.Record.ID, raw)
	if err != nil {
		t.Fatal(err)
	}
	job.Record = record
	return job
}
func TestGenerationProjectionNilOutcomeIsUnknownAndUnconfirmedNeverStoresSecret(t *testing.T) {
	s, r, job, task, subject, _ := generationResultProjectionFixture(t)
	task.Status = "completed"
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	state, _, _ := resultState(t, s, job)
	if state != "processing" {
		t.Fatal("status without receipt became terminal", state)
	}
	if err := r.Unconfirmed(context.Background(), job, errors.New("Bearer sk-SECRET /private/key.json https://secret.invalid")); err != nil {
		t.Fatal(err)
	}
	state, rev, text := resultState(t, s, job)
	if terminalGeneration(state) || strings.Contains(text, "SECRET") || strings.Contains(text, "private/key") {
		t.Fatal("unconfirmed changed outcome/leaked", state, text)
	}
	if err := r.Unconfirmed(context.Background(), job, errors.New("new network text")); err != nil {
		t.Fatal(err)
	}
	_, sameRev, _ := resultState(t, s, job)
	if sameRev != rev {
		t.Fatal("same unknown created endless revisions")
	}
}
func TestGenerationProjectionConfirmedReceiptMustBeSavedFirst(t *testing.T) {
	s, r, job, task, subject, _ := generationResultProjectionFixture(t)
	task.Status = "failed"
	task.Outcome = &protocol.TaskOutcome{Status: "failed", Error: &protocol.TaskError{Code: "rejected", Message: "upstream private text"}, RecordedAt: 2}
	if err := r.Observe(context.Background(), subject, job, task); err == nil {
		t.Fatal("public state became final before receipt save")
	}
	state, _, _ := resultState(t, s, job)
	if state != "submitting" {
		t.Fatal(state)
	}
	job = saveConfirmedResult(t, r, job, task)
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	state, _, text := resultState(t, s, job)
	if state != "failed" || strings.Contains(text, "private") {
		t.Fatal(state, text)
	}
	if err := r.Unconfirmed(context.Background(), job, errors.New("late failure")); err != nil {
		t.Fatal(err)
	}
	state, _, _ = resultState(t, s, job)
	if state != "failed" {
		t.Fatal("known outcome overwritten")
	}
}
func TestGenerationProjectionCancelledDecisionKeepsConfirmedReceipt(t *testing.T) {
	s, r, job, task, subject, _ := generationResultProjectionFixture(t)
	task.Status = "cancelled"
	task.Outcome = &protocol.TaskOutcome{Status: "completed", Result: json.RawMessage(`{"resources":[{"id":"confirmed"}]}`), RecordedAt: 2}
	job = saveConfirmedResult(t, r, job, task)
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	state, _, _ := resultState(t, s, job)
	if state != "cancelled" {
		t.Fatal("cancel decision overwritten", state)
	}
	record, err := r.Intakes.DispatchStore().Get(context.Background(), "owner", job.Record.ID)
	if err != nil || !strings.Contains(string(record.Envelope.Value), `"execution_outcome"`) {
		t.Fatal("actual completed receipt lost", err)
	}
}
func TestGenerationProjectionLateRevocationDoesNotLoseSavedReceipt(t *testing.T) {
	s, r, job, task, subject, authority := generationResultProjectionFixture(t)
	task.Status = "failed"
	task.Outcome = &protocol.TaskOutcome{Status: "failed", RecordedAt: 2}
	job = saveConfirmedResult(t, r, job, task)
	authority.revokeAt.Store(2)
	if err := r.Observe(context.Background(), subject, job, task); err == nil {
		t.Fatal("late revocation accepted")
	}
	state, _, _ := resultState(t, s, job)
	if state != "submitting" {
		t.Fatal("revoked projection committed", state)
	}
	if err := r.Unconfirmed(context.Background(), job, errors.New("revoked token")); err != nil {
		t.Fatal("could not retain unknown after revocation", err)
	}
	record, err := r.Intakes.DispatchStore().Get(context.Background(), "owner", job.Record.ID)
	if err != nil || record.Status != "completed" {
		t.Fatal("confirmed receipt dropped", err)
	}
}
func TestGenerationProjectionObservationRejectsStaleScopeAndDoesNotRegressProgress(t *testing.T) {
	s, r, job, task, subject, _ := generationResultProjectionFixture(t)
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	task.Status = "processing"
	task.Progress = 70
	task.UpdatedAt = 3
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	task.Status = "pending"
	task.Progress = 20
	task.UpdatedAt = 2
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	state, _, _ := resultState(t, s, job)
	if state != "processing" {
		t.Fatal("stale response regressed task", state)
	}
	subject.Owner = "other"
	if err := r.Observe(context.Background(), subject, job, task); err == nil {
		t.Fatal("foreign subject projected result")
	}
}

func TestGenerationProjectionRetainsPublicModelFailureReason(t *testing.T) {
	s, r, job, task, subject, _ := generationResultProjectionFixture(t)
	task.Status = "failed"
	task.Outcome = &protocol.TaskOutcome{Status: "failed", Error: &protocol.TaskError{Code: "upstream_rejected", Message: "模型参数未通过校验：seconds must be 4 to 15"}, RecordedAt: 2}
	job = saveConfirmedResult(t, r, job, task)
	if err := r.Observe(context.Background(), subject, job, task); err != nil {
		t.Fatal(err)
	}
	state, _, text := resultState(t, s, job)
	if state != "failed" || !strings.Contains(text, "seconds must be 4 to 15") {
		t.Fatal(state, text)
	}
}
