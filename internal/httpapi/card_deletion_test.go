package httpapi

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type deleteHTTPFixture struct {
	calls []string
	after func()
}

func (f *deleteHTTPFixture) Impact(ctx context.Context, owner string, in project.CardSelection, fresh func(context.Context) error) (project.CardDeletionImpact, error) {
	f.calls = append(f.calls, "preview:"+owner)
	if e := fresh(ctx); e != nil {
		return project.CardDeletionImpact{}, e
	}
	if f.after != nil {
		f.after()
	}
	return project.CardDeletionImpact{Confirmation: "private"}, nil
}
func (f *deleteHTTPFixture) Delete(ctx context.Context, owner string, in project.CardDeletionInput, fresh func(context.Context) error) (project.CardCleanup, error) {
	f.calls = append(f.calls, "delete:"+owner)
	if e := fresh(ctx); e != nil {
		return project.CardCleanup{}, e
	}
	if f.after != nil {
		f.after()
	}
	return project.CardCleanup{RequestID: in.Request}, nil
}
func TestCardDeletionRoutesNeedOriginalSessionCSRFValidSelectionAndLateAuthority(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	for _, operation := range []string{"deletion-impact", "deletions"} {
		t.Run(operation, func(t *testing.T) {
			a := &generationWriteAuthority{}
			f := &deleteHTTPFixture{}
			host, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
			if e != nil {
				t.Fatal(e)
			}
			mux := http.NewServeMux()
			(CardDeletions{Records: f}).Install(mux)
			h := host.Handler(mux)
			path := "/v1/visual-workshop/asset-cards/" + operation
			body := `{"card_ids":["` + id + `"]}`
			if operation == "deletions" {
				body = `{"card_ids":["` + id + `"],"preview_card_ids":["` + id + `"],"request_id":"` + id + `","confirmation":"` + strings.Repeat("a", 64) + `"}`
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "http://127.0.0.1:9361"+path, strings.NewReader(body)))
			if w.Code != 401 || len(f.calls) != 0 {
				t.Fatal(w.Code, f.calls)
			}
			w = generationWriteCall(context.Background(), h, "POST", path, body, "", false)
			if w.Code != 403 || len(f.calls) != 0 {
				t.Fatal(w.Code, f.calls)
			}
			w = generationWriteCall(context.Background(), h, "POST", path, `{"card_ids":["bad"]}`, "", true)
			if w.Code != 422 || len(f.calls) != 0 {
				t.Fatal(w.Code, f.calls)
			}
			w = generationWriteCall(context.Background(), h, "POST", path, body, "", true)
			if w.Code != 200 || len(f.calls) != 1 || !strings.HasSuffix(f.calls[0], ":owner") {
				t.Fatal(w.Code, w.Body.String(), f.calls)
			}
			f.after = func() { a.revoked = true }
			w = generationWriteCall(context.Background(), h, "POST", path, body, "", true)
			if w.Code != 401 || strings.Contains(w.Body.String(), "private") {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}
