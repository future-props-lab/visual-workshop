package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/embedded"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

func TestVisualCertificationEmbeddedBrowserSession(t *testing.T) {
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err = schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "visual")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := apphost.EmbeddedConfig{Root: filepath.Join(root, "core"), ApplicationID: "dsh-visual-workshop", Origin: "http://127.0.0.1:9361"}
	provider := embedded.Provider{}
	grant, err := provider.Initialize(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := provider.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	login, err := runtime.Core.LocalDesktopSession(ctx, grant.Bridge.Token)
	if err != nil {
		t.Fatal(err)
	}
	session, err := runtime.Core.Introspect(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	if session.Kind != "browser" || session.Audience != cfg.ApplicationID || session.Account.Role != "admin" {
		t.Fatal("expected the embedded workshop administrator browser session")
	}
	_, err = db.Exec(`INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at)
        VALUES ('example',?,'Example','canvas','draft',0,0,'2026','2026')`, session.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte(strings.Repeat("s", 32))
	host, err := apphost.New(apphost.Config{Origin: cfg.Origin, CoreOrigin: cfg.Origin, Core: runtime.Core, SessionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewProjects(db, nil)
	mux := http.NewServeMux()
	(pc.Handler{Kind: "visual", Apply: store.CertifyProject}).Install(mux)
	handler := host.Handler(mux)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(session.ID))
	csrf := hex.EncodeToString(mac.Sum(nil))
	patch := func(body string, want int, expected pc.Result) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodPatch, cfg.Origin+"/v1/account/project-certification/visual/example", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "dsh_visual_workshop_session", Value: login.Token})
		r.Header.Set("Origin", cfg.Origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("expected HTTP %d, got %d", want, w.Code)
		}
		var result pc.Result
		if want == 200 && (json.Unmarshal(w.Body.Bytes(), &result) != nil || result != expected) {
			t.Fatalf("unexpected certification result: %+v", result)
		}
	}
	patch(`{"is_official":true,"expected_revision":0}`, 200, pc.Result{ID: "example", IsOfficial: true, Revision: 1})
	patch(`{"is_official":false,"expected_revision":1}`, 200, pc.Result{ID: "example", Revision: 2})
	if err := runtime.Core.Revoke(ctx, login.Token); err != nil {
		t.Fatal(err)
	}
	patch(`{"is_official":true,"expected_revision":2}`, 401, pc.Result{})
	current, err := store.Get(ctx, session.Account.ID, "example")
	if err != nil || current.Official || current.Revision != 2 {
		t.Fatal("unexpected marker after revocation", err)
	}
	var events int
	err = db.QueryRow("SELECT count(*) FROM project_certification_events WHERE actor_account_id=? AND project_id='example'", session.Account.ID).Scan(&events)
	if err != nil || events != 2 {
		t.Fatal("unexpected local certification events", events, err)
	}
}
