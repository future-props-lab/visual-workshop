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
	unavailable     bool
}

func (a *projectWriteAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	a.calls++
	if a.calls == a.revokeAt {
		if a.unavailable {
			return client.Session{}, &client.Error{Status: 503, Code: "unavailable"}
		}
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
	(ProjectDeletion{Repository: &storage.ProjectDeletion{Projects: store, Files: files}}).Install(mux)
	handler := host.Handler(mux)
	request := func(method, path, id, body string) *httptest.ResponseRecorder {
		auth.calls = 0
		return generationWriteCall(ctx, handler, method, path, body, id, true)
	}
	call := func(t *testing.T, method, path, id, body string, want int) project.Project {
		t.Helper()
		w := request(method, path, id, body)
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
	preview := path + "/deletion-impact"
	initial := request("GET", preview, "", "")
	var impact project.DeletionImpact
	if initial.Code != 200 || json.Unmarshal(initial.Body.Bytes(), &impact) != nil || len(impact.Confirmation) != 64 || impact.Revision != 0 {
		t.Fatal("missing initial deletion preview")
	}
	removal, err := json.Marshal(project.DeletionInput{Confirmation: impact.Confirmation})
	if err != nil {
		t.Fatal(err)
	}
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

	t.Run("check access again before returning project data", func(t *testing.T) {
		t.Cleanup(func() { auth.revokeAt = 0; auth.unavailable = false })
		for _, tc := range []struct {
			name, method, url, body string
			check, want             int
		}{
			{"list", "GET", base, "", 2, 200},
			{"detail", "GET", path, "", 2, 200},
			{"canvas", "GET", path + "/canvas", "", 2, 200},
			// Entry, transaction admission and the read of the conflicting snapshot.
			{"conflict", "PATCH", path, patch, 3, 409},
			{"impact", "GET", preview, "", 2, 200},
			{"delete conflict", "DELETE", path + "?expected_revision=0", string(removal), 3, 409},
		} {
			t.Run(tc.name, func(t *testing.T) {
				auth.revokeAt = 0
				ok := request(tc.method, tc.url, "", tc.body)
				marker := first.ID
				if tc.url == preview || tc.method == "DELETE" {
					marker = `"confirmation"`
				}
				if ok.Code != tc.want || !strings.Contains(ok.Body.String(), marker) {
					t.Fatalf("expected project in status %d, got %d", tc.want, ok.Code)
				}
				auth.revokeAt = tc.check
				for status, code := range map[int]string{401: "core_identity_revoked", 503: "core_identity_unavailable"} {
					auth.unavailable = status == 503
					w := request(tc.method, tc.url, "", tc.body)
					var problem map[string]json.RawMessage
					if w.Code != status || json.Unmarshal(w.Body.Bytes(), &problem) != nil || string(problem["code"]) != `"`+code+`"` {
						t.Errorf("expected %d %s, got %d %s", status, code, w.Code, problem["code"])
						continue
					}
					for _, field := range []string{"items", "current", "id", "projectId", "project_id", "document", "nodes", "confirmation", "cards"} {
						if problem[field] != nil {
							t.Errorf("authorization error exposed %s", field)
						}
					}
				}
			})
		}
	})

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
