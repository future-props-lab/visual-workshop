package storage

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type cancelAuthority struct {
	apphost.Authority
	session string
	account string
	revoked atomic.Bool
}

func (*cancelAuthority) ApplicationID() string { return "dsh-visual-workshop" }
func (a *cancelAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	if token != "cancel-current-token" || a.revoked.Load() {
		return client.Session{}, errors.New("wrong actor")
	}
	account := a.account
	if account == "" {
		account = "owner"
	}
	return client.Session{ID: a.session, Kind: "browser", Audience: a.ApplicationID(), Expires: time.Now().Unix() + 3600, Account: protocol.Account{ID: account, Role: "user", Active: true}}, ctx.Err()
}

type generationCancelFixture struct {
	s         *Projects
	repo      *GenerationIntakes
	cancel    *GenerationCancels
	job       generation.Job
	subject   generationrun.Subject
	admission generation.Admission
	authority *cancelAuthority
}

func cancellationFixture(t *testing.T) generationCancelFixture {
	return cancellationSpec(t, 1, "image")
}
func cancellationSpec(t *testing.T, count int, kind string) generationCancelFixture {
	t.Helper()
	s, repo, plan, batch := intakeFixture(t, count, false)
	if kind == "video" {
		raw := json.RawMessage(`{"kind":"video","model_id":"model","prompt":"Cancel synthetic queued video"}`)
		request, err := generationinput.Normalize(raw)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := s.PrepareGenerationSnapshot(context.Background(), "owner", plan.Project(), raw, generationinput.DefaultRules())
		if err != nil {
			t.Fatal(err)
		}
		plan, err = generation.Build(plan.Project(), protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "openai", ProviderName: "Provider", ModelSlug: "minimax_h3_801", ReferenceRules: protocol.GenerationReferenceRules{FrameConstraints: true}}, request, snap, 1)
		if err != nil {
			t.Fatal(err)
		}
	}
	old := intakeActor(t, "session")
	if _, _, err := repo.Start(context.Background(), "request", plan, old, batch, intakeFresh); err != nil {
		t.Fatal(err)
	}
	admission, err := repo.CommitPrepared(context.Background(), plan, map[string]protocol.Resource{}, batch, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	job, err := repo.NativeGenerationJob(context.Background(), "owner", admission.Records[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	authority := &cancelAuthority{session: "replacement-session"}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	return generationCancelFixture{s, repo, &GenerationCancels{Intakes: repo, Jobs: host.BackgroundJobs()}, job, generationrun.Subject{Owner: "owner", Token: "cancel-current-token", Actor: intakeActor(t, "replacement-session")}, admission, authority}
}
func TestGenerationCancelPreparedAllowsCurrentSameOwnerAndInvalidatesOriginalPermit(t *testing.T) {
	f := cancellationFixture(t)
	raw, err := f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, json.Number("0"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"status":"cancelled"`) {
		t.Fatal(string(raw))
	}
	record, err := f.repo.DispatchStore().Get(context.Background(), "owner", f.job.Record.ID)
	if err != nil || record.Status != "cancelled" || record.TaskID != "" {
		t.Fatal("local states split", err)
	}
	if _, err = f.repo.MarkGenerationIssuing(context.Background(), f.job, f.job.Intake.Actor); err == nil {
		t.Fatal("cancelled task became submitting")
	}
	core := &cancelForbiddenCore{}
	runner := dispatch.Runner{Store: f.repo.DispatchStore(), Core: core}
	if _, err = runner.StartOwned(context.Background(), "old-token", f.admission.Permits[0], nil); err == nil || core.calls.Load() != 0 {
		t.Fatal("old permit issued after cancel", err)
	}
}

type cancelForbiddenCore struct {
	dispatch.Core
	calls atomic.Int64
}

func (*cancelForbiddenCore) ApplicationID() string { return "dsh-visual-workshop" }
func (c *cancelForbiddenCore) Submit(context.Context, string, protocol.Execution) (protocol.Task, error) {
	c.calls.Add(1)
	return protocol.Task{}, errors.New("forbidden submit")
}
func TestGenerationCancelPreparedSingleWinnerAndWorkerFence(t *testing.T) {
	f := cancellationFixture(t)
	var wg sync.WaitGroup
	var wins atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, "0"); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("not one CAS winner", wins.Load())
	}
	g := cancellationFixture(t)
	if _, err := g.repo.MarkGenerationIssuing(context.Background(), g.job, g.job.Intake.Actor); err != nil {
		t.Fatal(err)
	}
	if _, err := g.cancel.Cancel(context.Background(), g.subject, g.job.Record.ID, "0"); err == nil {
		t.Fatal("cancel adopted submitting work")
	}
}
func TestGenerationCancelPreparedIgnoreRollsBackBothRowsAndRejectsOldScope(t *testing.T) {
	for _, kind := range []string{"ignore", "dispatch-ignore", "revision", "legacy", "foreign", "audio"} {
		t.Run(kind, func(t *testing.T) {
			f := cancellationFixture(t)
			switch kind {
			case "ignore":
				f.s.db.Exec(`CREATE TRIGGER ignore_cancel BEFORE UPDATE OF status ON visual_generation_tasks WHEN NEW.status='cancelled' BEGIN SELECT RAISE(IGNORE); END`)
			case "dispatch-ignore":
				f.s.db.Exec(`CREATE TRIGGER ignore_dispatch_cancel BEFORE UPDATE OF status ON dispatch WHEN NEW.status='cancelled' BEGIN SELECT RAISE(IGNORE); END`)
			case "revision":
				f.s.db.Exec(`UPDATE visual_generation_tasks SET revision=2 WHERE id=?`, f.job.Record.ID)
			case "legacy":
				f.s.db.Exec(`DELETE FROM visual_native_generation_intakes WHERE id=?`, f.job.Intake.Plan.ID())
			case "foreign":
				f.subject.Owner = "other"
			case "audio":
				f.s.db.Exec(`UPDATE visual_generation_tasks SET generation_kind='audio' WHERE id=?`, f.job.Record.ID)
			}
			if _, err := f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, "0"); err == nil {
				t.Fatal("unsafe cancel succeeded")
			}
			record, err := f.repo.DispatchStore().Get(context.Background(), "owner", f.job.Record.ID)
			if err != nil || record.Status != "prepared" {
				t.Fatal("dispatch changed without Source", err)
			}
		})
	}
}

func TestGenerationCancelVideoAndBatchCountersUseOwnedSourceFacts(t *testing.T) {
	video := cancellationSpec(t, 1, "video")
	if _, err := video.cancel.Cancel(context.Background(), video.subject, video.job.Record.ID, "0"); err != nil {
		t.Fatal("queued video refused", err)
	}
	batch := cancellationSpec(t, 4, "image")
	for i, r := range batch.admission.Records {
		if _, err := batch.cancel.Cancel(context.Background(), batch.subject, r.ID, "0"); err != nil {
			t.Fatal(err)
		}
		var state string
		var count int
		if err := batch.s.db.QueryRow(`SELECT status,cancelled_count FROM visual_generation_batches WHERE id=?`, batch.job.Intake.Plan.ID()).Scan(&state, &count); err != nil || count != i+1 {
			t.Fatal(state, count, err)
		}
		if i == 3 && state != "cancelled" {
			t.Fatal("all cancelled children left batch active")
		}
	}
}

func TestGenerationCancelAndManagerIssueRaceShareOneSourceTransaction(t *testing.T) {
	for i := 0; i < 4; i++ {
		f := cancellationFixture(t)
		gate := make(chan struct{})
		result := make(chan error, 2)
		go func() {
			<-gate
			_, err := f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, "0")
			result <- err
		}()
		go func() {
			<-gate
			_, err := f.repo.MarkGenerationIssuing(context.Background(), f.job, f.job.Intake.Actor)
			result <- err
		}()
		close(gate)
		a, b := <-result, <-result
		if (a == nil) == (b == nil) {
			t.Fatal("cancel/issue did not choose one winner", a, b)
		}
		var state string
		f.s.db.QueryRow(`SELECT status FROM visual_generation_tasks WHERE id=?`, f.job.Record.ID).Scan(&state)
		record, err := f.repo.DispatchStore().Get(context.Background(), "owner", f.job.Record.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state == "cancelled" && record.Status != "cancelled" || state == "submitting" && record.Status != "prepared" {
			t.Fatal("split race state", state, record.Status)
		}
	}
}
