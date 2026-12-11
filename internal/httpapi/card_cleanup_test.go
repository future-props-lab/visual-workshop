package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type cleanupHTTPFixture struct {
	calls []string
	after func()
}

func (f *cleanupHTTPFixture) Pending(_ context.Context, owner string) ([]project.CardCleanupSummary, error) {
	f.calls = append(f.calls, "list:"+owner)
	if f.after != nil {
		f.after()
	}
	return []project.CardCleanupSummary{{RequestID: "private-cleanup", Files: 1}}, nil
}
func (f *cleanupHTTPFixture) Status(_ context.Context, owner, id string) (project.CardCleanup, error) {
	f.calls = append(f.calls, "get:"+owner+":"+id)
	if f.after != nil {
		f.after()
	}
	return project.CardCleanup{RequestID: id}, nil
}
func (f *cleanupHTTPFixture) Retry(ctx context.Context, owner, id string, fresh func(context.Context) error) (project.CardCleanup, error) {
	f.calls = append(f.calls, "retry:"+owner+":"+id)
	if e := fresh(ctx); e != nil {
		return project.CardCleanup{}, e
	}
	if f.after != nil {
		f.after()
	}
	return project.CardCleanup{RequestID: id}, nil
}
func TestCardCleanupRoutesRequireAccountCSRFAndLateAuthority(t *testing.T) {
	const id = "b64902a1-0027-4058-b587-f6fa10ef272c"
	for _, tc := range []struct {
		method, path string
		write        bool
		want         string
	}{{"GET", "", false, "list:owner"}, {"GET", "/" + id, false, "get:owner:" + id}, {"POST", "/" + id + "/retry", true, "retry:owner:" + id}} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			f := &cleanupHTTPFixture{}
			a := &generationWriteAuthority{}
			host, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
			if e != nil {
				t.Fatal(e)
			}
			mux := http.NewServeMux()
			(CardCleanups{Records: f}).Install(mux)
			h := host.Handler(mux)
			path := "/v1/visual-workshop/asset-cards/cleanups" + tc.path
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, "http://127.0.0.1:9361"+path, nil))
			if w.Code != 401 || len(f.calls) != 0 {
				t.Fatal("anonymous cleanup", w.Code, f.calls)
			}
			if tc.write {
				w = generationWriteCall(context.Background(), h, tc.method, path, "", "", false)
				if w.Code != 403 || len(f.calls) != 0 {
					t.Fatal("missing CSRF", w.Code, f.calls)
				}
			}
			w = generationWriteCall(context.Background(), h, tc.method, path, "", "", tc.write)
			if w.Code != 200 || len(f.calls) != 1 || f.calls[0] != tc.want {
				t.Fatal("wrong route or account", w.Code, w.Body.String(), f.calls)
			}
			f.after = func() { a.revoked = true }
			w = generationWriteCall(context.Background(), h, tc.method, path, "", "", tc.write)
			if w.Code != 401 || strings.Contains(w.Body.String(), "private-cleanup") {
				t.Fatal("revoked receipt exposed", w.Code, w.Body.String())
			}
		})
	}
}
