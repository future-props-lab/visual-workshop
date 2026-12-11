package coregeneration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

type uploadBackgroundAuthority struct{ delegated bool }

func (*uploadBackgroundAuthority) ApplicationID() string { return ApplicationID }
func (a *uploadBackgroundAuthority) Exchange(ctx context.Context, _ string) (client.Credentials, error) {
	s, _ := a.Introspect(ctx, "browser-token")
	return client.Credentials{Token: "browser-token", Account: s.Account}, nil
}
func (a *uploadBackgroundAuthority) DelegatePlugin(ctx context.Context, token string) (client.Credentials, error) {
	if token != "browser-token" {
		return client.Credentials{}, context.Canceled
	}
	a.delegated = true
	s, _ := a.Introspect(ctx, "replacement-token")
	return client.Credentials{Token: "replacement-token", Account: s.Account}, nil
}
func (*uploadBackgroundAuthority) Revoke(context.Context, string) error { return nil }
func (a *uploadBackgroundAuthority) Introspect(_ context.Context, token string) (client.Session, error) {
	kind := "browser"
	if token == "replacement-token" && a.delegated {
		kind = "plugin"
	} else if token != "browser-token" {
		return client.Session{}, &client.Error{Status: 401}
	}
	sum := sha256.Sum256([]byte(token))
	return client.Session{ID: hex.EncodeToString(sum[:]), Kind: kind, Audience: ApplicationID, Expires: time.Now().Add(time.Hour).Unix(), Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, nil
}
func backgroundUploadPrincipal(t *testing.T) (apphost.Principal, *apphost.BackgroundJobs, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	authority := &uploadBackgroundAuthority{}
	origin := "http://127.0.0.1:9361"
	access, err := apphost.NewPluginAccess(root, ApplicationID, origin)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(apphost.Config{Origin: origin, CoreOrigin: "http://127.0.0.1:19310", Core: authority, Plugin: access, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	var principal apphost.Principal
	handler := host.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err = apphost.Current(r.Context())
		if err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(200)
	}))
	call := func(method, path, body string, cookies []*http.Cookie, csrf, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		} else {
			r.Header.Set("Origin", origin)
			r.Header.Set("X-CSRF-Token", csrf)
			for _, cookie := range cookies {
				r.AddCookie(cookie)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := call("POST", "/v1/app/login", `{}`, nil, "", "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var state *http.Cookie
	for _, cookie := range w.Result().Cookies() {
		if strings.HasSuffix(cookie.Name, "_login_state") {
			state = cookie
		}
	}
	if state == nil {
		t.Fatal("missing login state")
	}
	body, _ := json.Marshal(map[string]string{"ticket": "synthetic-ticket", "state": state.Value})
	w = call("POST", "/v1/app/session", string(body), []*http.Cookie{state}, "", "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	csrf := ""
	for _, cookie := range cookies {
		if strings.HasSuffix(cookie.Name, "_csrf") {
			csrf = cookie.Value
		}
	}
	if w = call("POST", "/v1/app/plugin", `{}`, cookies, csrf, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var binding map[string]string
	if json.Unmarshal(raw, &binding) != nil {
		t.Fatal("invalid plugin binding")
	}
	if w = call("GET", "/v1/visual-workshop/projects", ``, nil, "", binding["token"]); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	return principal, host.BackgroundJobs(), root
}
func TestBackgroundPluginUploadsUseOriginalPairingWithoutBrowserImpersonation(t *testing.T) {
	u, input, _, journal, remote, _ := uploadsFixture(t)
	principal, jobs, root := backgroundUploadPrincipal(t)
	ctx := context.Background()
	proof, err := principal.CaptureBackgroundJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	private, err := proof.PrivateJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(private), principal.Token) {
		t.Fatal("bearer in input binding")
	}
	old := input
	input.Authorization = apphost.JobAuthorization{}
	input.BackgroundAuthorization = string(private)
	u.Authority = &uploadBackgroundAuthority{delegated: true}
	u.Jobs = jobs
	if !input.valid() || input.Key() == old.Key() {
		t.Fatal("plugin actor was merged with browser")
	}
	_, permit, err := u.Prepare(ctx, principal.Token, input)
	if err != nil || permit == nil {
		t.Fatal(err)
	}
	record, err := u.UploadNew(ctx, principal.Token, permit)
	if err != nil || record.Phase != "completed" {
		t.Fatal(err)
	}
	if remote.begins != 1 || remote.appends != 3 {
		t.Fatal("unexpected upload count", remote.begins, remote.appends)
	}
	raw, err := os.ReadFile(filepath.Join(root, "go-plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var privateBinding map[string]any
	if json.Unmarshal(raw, &privateBinding) != nil {
		t.Fatal("invalid private binding")
	}
	privateBinding["read_only"] = true
	if err = privatefile.JSON(filepath.Join(root, "go-plugin.json"), privateBinding); err != nil {
		t.Fatal(err)
	}
	observed, err := u.Observe(ctx, principal.Token, input)
	if err == nil || observed.Resource != nil {
		t.Fatal("readonly pairing exposed old resource")
	}
	saved, err := journal.Read(ctx, input.Key())
	if err != nil || saved.Phase != "completed" || saved.Resource == nil {
		t.Fatal("revocation erased real receipt", err)
	}
	dual := input
	dual.Authorization = old.Authorization
	if dual.valid() {
		t.Fatal("ambiguous dual actor accepted")
	}
	foreign := input
	foreign.Owner = "foreign"
	if foreign.valid() {
		t.Fatal("foreign owner proof accepted")
	}
	noncanonical := input
	noncanonical.BackgroundAuthorization = " " + noncanonical.BackgroundAuthorization
	if noncanonical.valid() {
		t.Fatal("noncanonical identity binding accepted")
	}
}

func TestExplicitNewPreparationDoesNotBorrowOldUnknownUploadPermit(t *testing.T) {
	u, input, _, journal, remote, _ := uploadsFixture(t)
	ctx := context.Background()
	input.AttemptID = "plan-a"
	remote.loseBegin = true
	_, permit, err := u.Prepare(ctx, "browser-token", input)
	if err != nil || permit == nil {
		t.Fatal(err)
	}
	if _, err = u.UploadNew(ctx, "browser-token", permit); err == nil {
		t.Fatal("lost begin was confirmed")
	}
	old, err := journal.Read(ctx, input.Key())
	if err != nil || old.Phase != "beginning" {
		t.Fatal("unknown original lost", err)
	}
	if _, again, err := u.Prepare(ctx, "browser-token", input); err != nil || again != nil {
		t.Fatal("old preparation regained permit", err)
	}
	next := input
	next.AttemptID = "plan-b"
	_, newPermit, err := u.Prepare(ctx, "browser-token", next)
	if err != nil || newPermit == nil {
		t.Fatal("explicit new plan collided with old upload", err)
	}
	result, err := u.UploadNew(ctx, "browser-token", newPermit)
	if err != nil || result.Phase != "completed" {
		t.Fatal(err)
	}
	if remote.begins != 2 {
		t.Fatal("new data upload identity was not explicit", remote.begins)
	}
	retained, err := journal.Read(ctx, input.Key())
	if err != nil || retained.Phase != "beginning" || retained.UploadID != "" {
		t.Fatal("new plan rewrote unknown original", err)
	}
}
