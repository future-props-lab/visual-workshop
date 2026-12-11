package storage

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type cancelQueuedCore struct {
	task    protocol.Task
	calls   int
	err     error
	before  func()
	sdk     *client.Client
	account string
	forged  bool
}

func (c *cancelQueuedCore) CancelQueued(ctx context.Context, token, id string) (client.QueuedCancellation, error) {
	c.calls++
	if c.forged {
		return client.QueuedCancellation{}, nil
	}
	cap, err := c.sdk.CancelQueued(ctx, token, id)
	if err == nil && c.before != nil {
		c.before()
	}
	return cap, err
}
func cancellationSDK(t *testing.T, c *cancelQueuedCore) *client.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/identity/introspect" {
			var in struct {
				ApplicationID string `json:"application_id"`
				Session       string `json:"session"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			if in.ApplicationID != "dsh-visual-workshop" || in.Session != "cancel-current-token" {
				w.WriteHeader(403)
				return
			}
			account := c.account
			if account == "" {
				account = "owner"
			}
			json.NewEncoder(w).Encode(client.Session{ID: "replacement-session", Kind: "browser", Audience: "dsh-visual-workshop", Expires: time.Now().Unix() + 3600, Account: protocol.Account{ID: account, Role: "user", Active: true}})
			return
		}
		var in struct {
			Session, Method string
			Params          struct {
				ID         string `json:"id"`
				QueuedOnly bool   `json:"queued_only"`
			}
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || r.URL.Path != "/v1/applications/dsh-visual-workshop/rpc" || in.Session != "cancel-current-token" || in.Method != "task.cancel" || in.Params.ID != c.task.ID || !in.Params.QueuedOnly {
			w.WriteHeader(403)
			return
		}
		if c.err != nil {
			var problem *fault.Error
			if errors.As(c.err, &problem) {
				w.WriteHeader(problem.Status)
				json.NewEncoder(w).Encode(problem)
				return
			}
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		json.NewEncoder(w).Encode(c.task)
	}))
	t.Cleanup(server.Close)
	sdk, err := client.New(server.URL, "dsh-visual-workshop", strings.Repeat("c", 43))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sdk.CloseIdleConnections)
	return sdk
}
func boundCancellation(t *testing.T) (generationCancelFixture, *cancelQueuedCore) {
	t.Helper()
	f := cancellationFixture(t)
	if _, err := f.repo.MarkGenerationIssuing(context.Background(), f.job, f.job.Intake.Actor); err != nil {
		t.Fatal(err)
	}
	record, err := f.repo.DispatchStore().BeginSubmit(context.Background(), "owner", f.job.Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	queued := protocol.Task{ID: "core-queued", Request: record.Envelope.Request, Status: "queued", UpdatedAt: 3}
	record, err = f.repo.DispatchStore().BindTask(context.Background(), "owner", record.ID, queued)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.db.Exec(`UPDATE visual_generation_tasks SET status='queued',revision=2 WHERE id=?`, record.ID); err != nil {
		t.Fatal(err)
	}
	f.job.Record = record
	cancelled := queued
	cancelled.Status = "cancelled"
	cancelled.UpdatedAt = 4
	core := &cancelQueuedCore{task: cancelled}
	core.sdk = cancellationSDK(t, core)
	f.cancel.Core = core
	return f, core
}
func TestGenerationCancelCoreBoundRequiresQueueOnlyExactAcknowledgement(t *testing.T) {
	for _, kind := range []string{"success", "lost-ack", "issued", "wrong-request", "cas-race", "processing", "forged-cap"} {
		t.Run(kind, func(t *testing.T) {
			f, core := boundCancellation(t)
			switch kind {
			case "forged-cap":
				core.forged = true
			case "lost-ack":
				core.err = io.ErrUnexpectedEOF
			case "issued":
				core.err = fault.New(409, "task_already_issued", "")
			case "wrong-request":
				core.task.Request.Prompt = "changed"
			case "cas-race":
				core.before = func() { f.s.db.Exec(`UPDATE visual_generation_tasks SET revision=3 WHERE id=?`, f.job.Record.ID) }
			case "processing":
				f.s.db.Exec(`UPDATE visual_generation_tasks SET status='processing',revision=3 WHERE id=?`, f.job.Record.ID)
			}
			_, err := f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, "2")
			var state string
			f.s.db.QueryRow(`SELECT status FROM visual_generation_tasks WHERE id=?`, f.job.Record.ID).Scan(&state)
			if kind == "success" {
				if err != nil || state != "cancelled" || core.calls != 1 {
					t.Fatal("known queue cancel not projected", state, err)
				}
			} else if err == nil || state == "cancelled" {
				t.Fatal("unconfirmed/issued cancel projected", kind, state, err)
			}
			if kind == "processing" && core.calls != 0 {
				t.Fatal("active source reached Core cancel")
			}
		})
	}
}

func TestGenerationCancelConfirmedQueueFactSurvivesLateRevokeAndDisconnect(t *testing.T) {
	for _, kind := range []string{"revoked", "disconnect"} {
		t.Run(kind, func(t *testing.T) {
			f, core := boundCancellation(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			core.before = func() {
				if kind == "revoked" {
					f.authority.revoked.Store(true)
				} else {
					cancel()
				}
			}
			raw, err := f.cancel.Cancel(ctx, f.subject, f.job.Record.ID, "2")
			if err == nil || len(raw) != 0 || core.calls != 1 {
				t.Fatal("late invalid HTTP actor received data or repeated cancel", err, len(raw), core.calls)
			}
			var state string
			var revision int64
			if e := f.s.db.QueryRow(`SELECT status,revision FROM visual_generation_tasks WHERE id=?`, f.job.Record.ID).Scan(&state, &revision); e != nil || state != "cancelled" || revision != 3 {
				t.Fatal("confirmed queue fact discarded", kind, state, revision, e)
			}
		})
	}
}

func (a *cancelAuthority) Directory(ctx context.Context, canonical string, ids, names []string) (client.Directory, error) {
	return client.Directory{Caller: client.DirectoryCaller{DirectoryAccount: client.DirectoryAccount{ID: canonical, Active: true}}, Profiles: []client.DirectoryAccount{}}, ctx.Err()
}
func TestGenerationCancelBoundCanonicalAccountRemainsSeparateFromProviderAlias(t *testing.T) {
	f, core := boundCancellation(t)
	f.authority.account = "canonical-account"
	core.account = "canonical-account"
	raw, _ := json.Marshal(map[string]any{"version": 1, "application": "dsh-visual-workshop", "kind": "browser", "identity": apphost.JobAuthorization{AccountID: "canonical-account", OwnerID: "owner", Role: "user", SessionID: "replacement-session"}})
	actor, err := apphost.RestoreBackgroundJobAuthorization(raw)
	if err != nil {
		t.Fatal(err)
	}
	f.subject.Actor = actor
	if _, err = f.cancel.Cancel(context.Background(), f.subject, f.job.Record.ID, "2"); err != nil {
		t.Fatal("canonical account confused with provider owner", err)
	}
	if blockers, err := f.repo.DispatchStore().LifecycleBlockers(context.Background()); err != nil || len(blockers) != 0 {
		t.Fatal("verified cancelled dispatch still blocks shutdown", blockers, err)
	}
}
