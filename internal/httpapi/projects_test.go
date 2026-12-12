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

type projectWriteAuthority struct {
	generationWriteAuthority
	calls, revokeAt int
}

func (a *projectWriteAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	a.calls++
	if a.calls == a.revokeAt {
		return client.Session{}, &client.Error{Status: 401, Code: "unauthorized"}
	}
	return a.generationWriteAuthority.Introspect(ctx, token)
}

func TestProjectHTTPWrite(t *testing.T) {
	const origin = "http://127.0.0.1:9361"
	const base = "/v1/visual-workshop/projects"
	const input = `{"title":"First","kind":"canvas"}`
	const patch = `{"title":"New","expected_revision":0}`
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

	auth := &projectWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: origin, CoreOrigin: "http://127.0.0.1:19310", Core: auth, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(Projects{Service: project.Service{Repository: store}}).Install(mux)
	handler := host.Handler(mux)
	call := func(t *testing.T, method, path, id, body string, want int) project.Project {
		t.Helper()
		auth.calls = 0
		w := generationWriteCall(ctx, handler, method, path, body, id, true)
		if w.Code != want {
			t.Fatalf("%s status %d, want %d", method, w.Code, want)
		}
		if want == 409 || want == 503 {
			expected := "revision_conflict"
			if want == 503 {
				expected = "retention_unconfirmed"
			} else if method == http.MethodPost {
				expected = "idempotency_conflict"
			}
			var problem struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil || problem.Code != expected {
				t.Fatalf("expected %s, got %s", expected, problem.Code)
			}
		}
		var result project.Project
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.ID == "" {
				t.Fatal("missing project result", err)
			}
		}
		return result
	}

	for _, invalid := range []string{"", "  ", strings.Repeat("x", 65)} {
		call(t, "POST", base, invalid, input, 422)
	}
	// Simulate a missing response by resending only the original request.
	first := call(t, "POST", base, "same", input, 200)
	t.Run("replay and explicit new intent", func(t *testing.T) {
		replay := call(t, "POST", base, "same", input, 200)
		if first.ID != replay.ID || first.Created != replay.Created || first.Revision != replay.Revision {
			t.Fatal("lost original create receipt")
		}
		call(t, "POST", base, "same", strings.Replace(input, "First", "Other", 1), 409)
		another := call(t, "POST", base, "new", input, 200)
		if another.ID == first.ID {
			t.Fatal("distinct create intent was replayed")
		}
		list, err := store.List(context.Background(), "owner")
		if err != nil || len(list) != 2 {
			t.Fatal("expected two distinct projects", err)
		}

	})

	t.Run("revoked replay", func(t *testing.T) {
		auth.revokeAt = 2
		t.Cleanup(func() { auth.revokeAt = 0 })
		call(t, "POST", base, "same", input, 401)
	})
	t.Run("revoked before create commit", func(t *testing.T) {
		auth.revokeAt = 3
		t.Cleanup(func() { auth.revokeAt = 0 })
		call(t, "POST", base, "new-revoked", input, 401)
		list, err := store.List(ctx, "owner")
		if err != nil || len(list) != 2 {
			t.Fatal("revoked creation committed", err)
		}
		auth.revokeAt = 0
		call(t, "POST", base, "new-revoked", input, 200)
	})
	path := base + "/" + first.ID
	unchanged := func(t *testing.T) {
		t.Helper()
		saved, err := store.Get(context.Background(), "owner", first.ID)
		if err != nil || saved.Revision != 0 || saved.Title != "First" {
			t.Fatal("failed patch changed stored project", err)
		}
	}
	t.Run("ignored update", func(t *testing.T) {
		if _, err := db.Exec("CREATE TRIGGER ignore_patch BEFORE UPDATE ON visual_workshop_projects BEGIN SELECT RAISE(IGNORE); END"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DROP TRIGGER ignore_patch"); err != nil {
				t.Error(err)
			}
		})
		call(t, "PATCH", path, "", patch, 409)
		unchanged(t)
	})
	t.Run("revoked entering transaction", func(t *testing.T) {
		auth.revokeAt = 2
		t.Cleanup(func() { auth.revokeAt = 0 })
		call(t, "PATCH", path, "", patch, 401)
		unchanged(t)
	})
	t.Run("revoked before commit", func(t *testing.T) {
		// Authenticate, refresh in the transaction, revoke after the UPDATE.
		auth.revokeAt = 3
		t.Cleanup(func() { auth.revokeAt = 0 })
		call(t, "PATCH", path, "", patch, 401)
		unchanged(t)
	})
	changed := call(t, "PATCH", path, "", patch, 200)
	if changed.Revision != 1 || changed.Title != "New" {
		t.Fatal("missing patch")
	}
	call(t, "PATCH", path, "", patch, 409)

	t.Run("replay waits only for this project's initial references", func(t *testing.T) {
		ctx := t.Context()
		const key = "pending-delivery"
		if _, err := db.Exec(`CREATE TRIGGER hold_delivery BEFORE UPDATE OF state ON visual_canvas_reference_mutations
			WHEN OLD.state='commit' AND NEW.state='delivered' AND json_extract(OLD."change",'$.resource_kind')='canvas'
			BEGIN SELECT RAISE(IGNORE); END`); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("DROP TRIGGER IF EXISTS hold_delivery")
		call(t, "POST", base, key, input, 503)
		var savedID string
		if err := db.QueryRow(`SELECT json_extract("change",'$.resource_id')
			FROM visual_canvas_reference_mutations WHERE state='commit' AND resource_revision=0 AND json_extract("change",'$.resource_kind')='canvas'`).Scan(&savedID); err != nil {
			t.Fatal(err)
		}

		// A later edit on a different project must not block its own creation receipt.
		edit, err := project.DecodeCanvas([]byte(`{"expected_revision":0,"nodes":[{"id":"note","kind":"text","title":"Title","text":"Edit","position":{"x":0,"y":0}}],"edges":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		if current, err := store.PutCanvas(ctx, "owner", first.ID, edit, context.Context.Err); err == nil || current.Revision != 1 {
			t.Fatal("expected a pending edit", err)
		}
		if got := call(t, "POST", base, "same", input, 200); got.ID != first.ID {
			t.Fatal("lost the completed creation")
		}
		t.Run("revoked while pending", func(t *testing.T) {
			auth.revokeAt = 2
			t.Cleanup(func() { auth.revokeAt = 0 })
			call(t, "POST", base, key, input, 401)
		})
		call(t, "POST", base, key, strings.Replace(input, "First", "Changed", 1), 409)
		call(t, "POST", base, key, input, 503)

		if _, err := db.Exec("DROP TRIGGER hold_delivery"); err != nil {
			t.Fatal(err)
		}
		if err := store.References.ResumePending(ctx); err != nil {
			t.Fatal(err)
		}
		if got := call(t, "POST", base, key, input, 200); got.ID != savedID {
			t.Fatal("recovery changed the project identity")
		}
	})
}
