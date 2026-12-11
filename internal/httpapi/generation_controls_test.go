package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type cancelHTTPFixture struct {
	calls    int
	expected json.Number
	subject  generationrun.Subject
	failure  error
	after    func()
}

func (f *cancelHTTPFixture) Cancel(ctx context.Context, s generationrun.Subject, id string, expected json.Number) (json.RawMessage, error) {
	f.calls++
	f.expected = expected
	f.subject = s
	if f.after != nil {
		f.after()
	}
	if f.failure != nil {
		return nil, f.failure
	}
	return json.RawMessage(`{"id":"task","status":"cancelled","revision":1}`), nil
}
func cancelHTTPHandler(t *testing.T, f *cancelHTTPFixture) (http.Handler, *generationWriteAuthority) {
	t.Helper()
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(GenerationControls{Canceller: f}).Install(mux)
	return host.Handler(mux), a
}
func TestGenerationCancelHTTPKeepsSourceIntegerBoundaryAndCurrentActor(t *testing.T) {
	for _, test := range []struct{ body, want string }{{`{"expected_revision":0}`, "0"}, {`{"expected_revision":" 2 "}`, "2"}, {`{"expected_revision":true}`, "1"}, {`{"expected_revision":1.0}`, "1"}, {`{"expected_revision":9007199254740993}`, "9007199254740993"}, {`{"expected_revision":"999999999999999999999999999999"}`, "999999999999999999999999999999"}} {
		f := &cancelHTTPFixture{}
		h, _ := cancelHTTPHandler(t, f)
		w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/generation-tasks/task/cancel", test.body, "", true)
		if w.Code != 200 || f.calls != 1 || f.expected.String() != test.want || f.subject.Owner != "owner" || f.subject.Token != "synthetic-session" || !f.subject.Actor.MatchesIdentity("owner", "dsh-visual-workshop") {
			t.Fatal(test.body, w.Code, w.Body.String(), f.expected)
		}
	}
	for _, body := range []string{`{}`, `{"expected_revision":null}`, `{"expected_revision":-1}`, `{"expected_revision":1.5}`, `{"expected_revision":[]}`} {
		f := &cancelHTTPFixture{}
		h, _ := cancelHTTPHandler(t, f)
		w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/generation-tasks/task/cancel", body, "", true)
		if w.Code != 422 || f.calls != 0 {
			t.Fatal("invalid revision reached storage", body, w.Code)
		}
	}
}
func TestGenerationCancelHTTPRequiresCSRFAndDoesNotLeakLateRevokedReply(t *testing.T) {
	f := &cancelHTTPFixture{}
	h, a := cancelHTTPHandler(t, f)
	if w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/generation-tasks/task/cancel", `{"expected_revision":0}`, "", false); w.Code != 403 || f.calls != 0 {
		t.Fatal("CSRF bypass", w.Code)
	}
	f.after = func() { a.revoked = true }
	w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/generation-tasks/task/cancel", `{"expected_revision":0}`, "", true)
	if w.Code != 401 || strings.Contains(w.Body.String(), `"status":"cancelled"`) {
		t.Fatal("revoked reply exposed task", w.Code, w.Body.String())
	}
}
func TestGenerationCancelHTTPConflictHasOnlySourceCurrentDTO(t *testing.T) {
	f := &cancelHTTPFixture{failure: &fault.Error{Status: 409, Code: "generation_cancel_conflict", Detail: "changed", Current: json.RawMessage(`{"id":"task","status":"processing","revision":2}`)}}
	h, _ := cancelHTTPHandler(t, f)
	w := generationWriteCall(context.Background(), h, "POST", "/v1/visual-workshop/generation-tasks/task/cancel", `{"expected_revision":0}`, "", true)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"current":{"id":"task"`) || strings.Contains(w.Body.String(), "Actor") {
		t.Fatal(w.Code, w.Body.String())
	}
}

type cancelPluginAuthority struct{ generationWriteAuthority }

func (a *cancelPluginAuthority) DelegatePlugin(context.Context, string) (client.Credentials, error) {
	return client.Credentials{Token: "separate-plugin-core-session", Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, nil
}
func (a *cancelPluginAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	if token == "separate-plugin-core-session" {
		return client.Session{ID: "plugin-session", Kind: "plugin", Audience: a.ApplicationID(), Expires: time.Now().Unix() + 3600, Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, nil
	}
	return a.generationWriteAuthority.Introspect(ctx, token)
}
func TestGenerationCancelReadOnlyPluginCannotPost(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	a := &cancelPluginAuthority{}
	access, err := apphost.NewPluginAccess(root, a.ApplicationID(), "http://127.0.0.1:9361")
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, Plugin: access, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	f := &cancelHTTPFixture{}
	mux := http.NewServeMux()
	(GenerationControls{Canceller: f}).Install(mux)
	h := host.Handler(mux)
	if w := generationWriteCall(context.Background(), h, "POST", "/v1/app/plugin", `{"read_only":true}`, "", true); w.Code != 200 {
		t.Fatal("pairing fixture", w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Token string }
	if json.Unmarshal(raw, &config) != nil || config.Token == "" {
		t.Fatal("pairing fixture missing private token")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:9361/v1/visual-workshop/generation-tasks/task/cancel", strings.NewReader(`{"expected_revision":0}`))
	r.Header.Set("Authorization", "Bearer "+config.Token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || f.calls != 0 {
		t.Fatal("read-only plugin cancelled", w.Code)
	}
}
