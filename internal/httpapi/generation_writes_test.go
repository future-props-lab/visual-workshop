package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type generationWriteAuthority struct{ generationAuthority }

func (a *generationWriteAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	s, err := a.generationAuthority.Introspect(ctx, token)
	s.Kind = "browser"
	s.Audience = a.ApplicationID()
	return s, err
}

type generationWriteFixture struct {
	calls, enqueued int
	id, project     string
	raw             json.RawMessage
	batch           *generation.Batch
	state           string
	createErr       error
	enqueueErr      error
	cancel          func()
	read            func()
}

func (f *generationWriteFixture) Create(ctx context.Context, s generationrun.Subject, id, project string, raw json.RawMessage, batch *generation.Batch) (generation.Admission, error) {
	f.calls++
	f.id, f.project, f.raw, f.batch = id, project, raw, batch
	if f.cancel != nil {
		f.cancel()
	}
	if f.createErr != nil {
		return generation.Admission{}, f.createErr
	}
	return generation.Admission{Result: json.RawMessage(`{"id":"accepted","status":"queued"}`)}, nil
}
func (f *generationWriteFixture) Ready(context.Context) error { return nil }
func (f *generationWriteFixture) Enqueue(s generationrun.Subject, a generation.Admission) (int, error) {
	f.enqueued++
	if f.enqueueErr != nil {
		return 0, f.enqueueErr
	}
	return 1, nil
}
func (f *generationWriteFixture) Get(ctx context.Context, owner, id string) (generation.StoredIntake, error) {
	if f.read != nil {
		f.read()
	}
	if owner != "owner" || id != "request" {
		return generation.StoredIntake{}, fault.New(404, "not_found", "")
	}
	return generation.StoredIntake{RequestID: id, State: f.state}, nil
}
func (f *generationWriteFixture) Observe(context.Context, string, string) (generation.Admission, error) {
	return generation.Admission{Result: json.RawMessage(`{"id":"accepted","status":"queued"}`)}, nil
}

func generationWriteHandler(t *testing.T, f *generationWriteFixture) (http.Handler, *generationWriteAuthority) {
	t.Helper()
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(GenerationWrites{Intake: f, Scheduler: f, Requests: f}).Install(mux)
	return host.Handler(mux), a
}
func generationWriteCall(ctx context.Context, h http.Handler, method, path, body, key string, csrf bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9361"+path, strings.NewReader(body)).WithContext(ctx)
	r.AddCookie(&http.Cookie{Name: "dsh_visual_workshop_session", Value: "synthetic-session"})
	r.Header.Set("Origin", "http://127.0.0.1:9361")
	r.Header.Set("X-FPL-Operation-ID", key)
	if csrf {
		m := hmac.New(sha256.New, []byte(strings.Repeat("s", 32)))
		m.Write([]byte("session"))
		r.Header.Set("X-CSRF-Token", hex.EncodeToString(m.Sum(nil)))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestGenerationWritesRequireCSRFAndStableIntentBeforePreparation(t *testing.T) {
	f := &generationWriteFixture{}
	h, _ := generationWriteHandler(t, f)
	path := "/v1/visual-workshop/projects/project/generation-tasks"
	if w := generationWriteCall(context.Background(), h, "POST", path, `{"kind":"image"}`, "request", false); w.Code != 403 || f.calls != 0 {
		t.Fatal("missing CSRF reached creator", w.Code)
	}
	if w := generationWriteCall(context.Background(), h, "POST", path, `{"kind":"image"}`, "", true); w.Code != 422 || f.calls != 0 {
		t.Fatal("missing intent reached creator", w.Code)
	}
	w := generationWriteCall(context.Background(), h, "POST", path, `{"kind":"image","seed":9007199254740993}`, "request", true)
	if w.Code != 200 || f.calls != 1 || f.enqueued != 1 || f.id != "request" || f.project != "project" || !strings.Contains(string(f.raw), "9007199254740993") || w.Header().Get("X-FPL-Operation-ID") != "request" {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestGenerationBatchHTTPPreservesSourceConstructionAndRefusesUnwiredComposite(t *testing.T) {
	f := &generationWriteFixture{}
	h, _ := generationWriteHandler(t, f)
	path := "/v1/visual-workshop/projects/project/generation-batches"
	w := generationWriteCall(context.Background(), h, "POST", path, `{"model_id":"model","prompt":"image","grid_size":4}`, "request", true)
	if w.Code != 200 || f.batch == nil || f.batch.GridSize != 4 || f.batch.GridOutput != "nodes" {
		t.Fatal(w.Code, w.Body.String())
	}
	request, err := generationinput.Normalize(f.raw)
	if err != nil || len(request.ExplicitFields) != 10 {
		t.Fatal("Source batch fields lost", request.ExplicitFields, err)
	}
	f.calls = 0
	w = generationWriteCall(context.Background(), h, "POST", path, `{"model_id":"model","prompt":"image","grid_size":9,"grid_output":"composite"}`, "other", true)
	if w.Code != 503 || f.calls != 0 {
		t.Fatal("unwired compositor admitted paid child tasks", w.Code)
	}
}
func TestGenerationRequestLookupReturnsOnlyOwnedPublicFactsAndRechecksActor(t *testing.T) {
	for _, state := range []string{"preparing", "active", "aborted"} {
		f := &generationWriteFixture{state: state}
		h, a := generationWriteHandler(t, f)
		w := generationWriteCall(context.Background(), h, "GET", "/v1/visual-workshop/generation-requests/request", "", "", false)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"`+state+`"`) {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, private := range []string{"plan", "actor", "token", "permits"} {
			if strings.Contains(w.Body.String(), private) {
				t.Fatal("private planning leaked")
			}
		}
		if strings.Contains(w.Body.String(), `"result":`) != (state == "active") {
			t.Fatal("unconfirmed request fabricated task result")
		}
		f.read = func() { a.revoked = true }
		w = generationWriteCall(context.Background(), h, "GET", "/v1/visual-workshop/generation-requests/request", "", "", false)
		if w.Code != 401 || strings.Contains(w.Body.String(), "accepted") {
			t.Fatal("late revoked actor read result", w.Code)
		}
	}
}
func TestGenerationFailedWriteReleasesOnlyWithoutAdmittedIntake(t *testing.T) {
	path := "/v1/visual-workshop/projects/project/generation-tasks"
	for _, tc := range []struct {
		name, key, state, code, detail string
		status                         int
	}{
		{"absent", "other", "", "generation_request_not_admitted", "画布已变化，请刷新后重试", 409},
		{"aborted", "request", "aborted", "generation_request_not_admitted", "画布已变化，请刷新后重试", 409},
		{"preparing", "request", "preparing", "generation_intake_unconfirmed", "不会重复提交", 503},
		{"active", "request", "active", "generation_intake_unconfirmed", "不会重复提交", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &generationWriteFixture{state: tc.state, createErr: fault.New(409, "canvas_revision_conflict", "画布已变化，请刷新后重试")}
			h, _ := generationWriteHandler(t, f)
			w := generationWriteCall(context.Background(), h, "POST", path, `{"kind":"image"}`, tc.key, true)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) || !strings.Contains(w.Body.String(), tc.detail) {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}
func TestGenerationEnqueueFailureKeepsAdmittedIntakeUnconfirmed(t *testing.T) {
	f := &generationWriteFixture{state: "active", enqueueErr: fault.New(409, "generation_service_stopping", "生成服务正在停止；原任务保留，不重新领取")}
	h, _ := generationWriteHandler(t, f)
	w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/projects/project/generation-tasks", `{"kind":"image"}`, "request", true)
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"code":"generation_intake_unconfirmed"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestGenerationAcceptedAdmissionEnqueuesBeforeDisconnectedResponse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &generationWriteFixture{cancel: cancel}
	h, _ := generationWriteHandler(t, f)
	_ = generationWriteCall(ctx, h, "POST", "/v1/visual-workshop/projects/project/generation-tasks", `{"kind":"image"}`, "request", true)
	if f.calls != 1 || f.enqueued != 1 {
		t.Fatal("HTTP cancellation prevented owned scheduling after successful admission")
	}
}
