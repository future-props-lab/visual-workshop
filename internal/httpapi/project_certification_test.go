package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type certificationAuthority struct {
	generationWriteAuthority
	role string
}

func (a *certificationAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	s, err := a.generationWriteAuthority.Introspect(ctx, token)
	s.Account.Role = a.role
	return s, err
}
func (a *certificationAuthority) Directory(_ context.Context, caller string, _, _ []string) (client.Directory, error) {
	var d client.Directory
	d.Caller.ID = caller
	d.Caller.Active = true
	return d, nil
}

func TestVisualCertificationHTTPWithMigrationAliasAndRestart(t *testing.T) {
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
	auth := &certificationAuthority{role: "user"}
	open := func() (*sql.DB, http.Handler) {
		db, err := schema.Open(ctx, root, "visual")
		if err != nil {
			t.Fatal(err)
		}
		host, err := apphost.New(apphost.Config{
			Core: auth, Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310",
			SessionSecret: []byte(strings.Repeat("s", 32)), OwnerAliases: map[string]string{"owner": "legacy-owner"},
		})
		if err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		store := storage.NewProjects(db, nil)
		(pc.Handler{Kind: "visual", Apply: store.CertifyProject}).Install(mux)
		return db, host.Handler(mux)
	}
	db, h := open()
	defer func() { db.Close() }()
	_, err = db.Exec(`INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at)
    VALUES ('mine','legacy-owner','Example','canvas','draft',0,0,'2026','2026'),
           ('other','unrelated','Private','canvas','draft',0,0,'2026','2026')`)
	if err != nil {
		t.Fatal(err)
	}
	const (
		mark   = `{"is_official":true,"expected_revision":0}`
		revoke = `{"is_official":false,"expected_revision":1}`
	)
	call := func(id, body, key string, csrf bool, want int) string {
		t.Helper()
		w := generationWriteCall(ctx, h, http.MethodPatch, "/v1/account/project-certification/visual/"+id, body, key, csrf)
		if w.Code != want || strings.Contains(w.Body.String(), "Private") {
			t.Fatalf("expected %d got %d: %s", want, w.Code, w.Body)
		}
		if want != 200 {
			return ""
		}
		var result pc.Result
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.ID != id || result.IsOfficial != (body == mark) || result.Revision != map[string]int64{mark: 1, revoke: 2}[body] {
			t.Fatal("incorrect result", w.Body.String(), err)
		}
		request := w.Header().Get("X-FPL-Operation-ID")
		if request == "" || (key != "" && request != key) {
			t.Fatal("missing or mismatched request id")
		}
		return request
	}
	call("mine", mark, "", true, 403)
	auth.role = "admin"
	call("mine", mark, "", false, 403)
	call("other", mark, "", true, 404)
	call("mine", `{"expected_revision":0}`, "", true, 422)
	key := call("mine", mark, "", true, 200)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, h = open()
	call("mine", mark, key, true, 200)
	call("mine", revoke, key, true, 409)
	call("mine", mark, "", true, 409)
	call("mine", revoke, "", true, 200)
	call("mine", mark, key, true, 409)
	var events, legacy int
	err = db.QueryRow(`SELECT (SELECT count(*) FROM project_certification_events
        WHERE owner_user_id='legacy-owner' AND actor_account_id='owner' AND length(actor_session_digest)=64
        AND kind='visual' AND project_id='mine'
        AND ((before_official=0 AND after_official=1 AND result_revision=1)
        OR (before_official=1 AND after_official=0 AND result_revision=2))),
        (SELECT count(*) FROM visual_certification_receipts)`).Scan(&events, &legacy)
	if err != nil || events != 2 || legacy != 0 {
		t.Fatal("unexpected event counts", events, legacy, err)
	}
}
