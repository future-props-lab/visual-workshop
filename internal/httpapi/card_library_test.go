package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type cardViewer struct{ generationWriteAuthority }

func (v *cardViewer) Introspect(ctx context.Context, token string) (client.Session, error) {
	s, err := v.generationWriteAuthority.Introspect(ctx, token)
	s.Account.Role = "viewer"
	return s, err
}

func TestLibraryCardRoutesWithSQLite(t *testing.T) {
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
	assetDB, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	defer assetDB.Close()
	policy := project.ReferencePolicy{}
	files, err := assets.New(ctx, assetDB, filepath.Join(root, "assets"), assets.PolicyDeclaration{Service: "visual", Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	refs, err := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", policy)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewProjects(db, refs)
	store.CardFiles = files
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(CreativeWrites{Writer: store}).Install(mux)
	h := host.Handler(mux)
	const base = "/v1/visual-workshop/asset-cards"
	const create = `{"kind":"character","title":"样本","design":"初始"}`
	const update = `{"kind":"character","title":"已改","design":"更新","expected_revision":0}`
	call := func(method, path, body, key string, csrf bool, status int) string {
		t.Helper()
		w := generationWriteCall(ctx, h, method, path, body, key, csrf)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d %s", method, path, w.Code, status, w.Body.String())
		}
		if status < 300 && (w.Header().Get("X-FPL-Operation-ID") == "" || key != "" && w.Header().Get("X-FPL-Operation-ID") != key) {
			t.Fatal("missing operation receipt")
		}
		return w.Body.String()
	}
	call("POST", base, create, "new", false, 403)
	raw := call("POST", base, create, "new", true, 201)
	if call("POST", base, create, "new", true, 201) != raw {
		t.Fatal("create replay changed response")
	}
	var card struct {
		ID, Title string
		Revision  int
	}
	if json.Unmarshal([]byte(raw), &card) != nil || card.ID == "" || card.Revision != 0 {
		t.Fatal(raw)
	}
	path := base + "/" + card.ID
	call("PUT", path, update, "save", false, 403)
	raw = call("PUT", path, update, "save", true, 200)
	if json.Unmarshal([]byte(raw), &card) != nil || card.Title != "已改" || card.Revision != 1 {
		t.Fatal(raw)
	}
	if call("PUT", path, update, "save", true, 200) != raw {
		t.Fatal("save replay changed response")
	}
	call("PUT", path, strings.Replace(update, "更新", "另一内容", 1), "save", true, 409)
	call("PUT", path, update, "", true, 409)
	call("PUT", path, strings.Replace(update, "0}", "1}", 1), "", true, 200)
	call("PUT", path, update, "save", true, 409)
	call("POST", base, create, "new", true, 409)
	a.revoked = true
	call("POST", base, create, "again", true, 401)
	viewer, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: &cardViewer{}, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	h = viewer.Handler(mux)
	call("POST", base, create, "viewer", true, 401)
	call("PUT", path, update, "viewer", true, 401)
}
