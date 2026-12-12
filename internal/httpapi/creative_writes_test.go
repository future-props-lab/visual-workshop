package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type creativeWriteFake struct {
	calls                   int
	owner, project, request string
	after                   func()
}

func (f *creativeWriteFake) ArchiveCards(ctx context.Context, owner string, _ project.CardArchiveInput, _ func(context.Context) error) (json.RawMessage, error) {
	f.calls++
	f.owner = owner
	return json.RawMessage(`[]`), nil
}

func (f *creativeWriteFake) PutCardImages(ctx context.Context, owner, id, card string, _ project.CardImageUpdate, _ func(context.Context) error) (json.RawMessage, error) {
	f.calls++
	f.owner = owner
	f.project = id
	return json.RawMessage(`{"id":"updated","revision":1}`), nil
}

func (f *creativeWriteFake) CreateCard(ctx context.Context, owner, id, request string, _ project.CardData, _ func(context.Context) error) (json.RawMessage, error) {
	f.calls++
	f.owner = owner
	f.project = id
	f.request = request
	if f.after != nil {
		f.after()
	}
	return json.RawMessage(`{"id":"created"}`), nil
}
func (f *creativeWriteFake) PutStoryboard(ctx context.Context, owner, id string, _ project.StoryboardInput, _ func(context.Context) error) (json.RawMessage, error) {
	f.calls++
	f.owner = owner
	f.project = id
	if f.after != nil {
		f.after()
	}
	return json.RawMessage(`{"revision":1,"shots":[]}`), nil
}
func TestCreativeWritesUseAppIdentityCSRFAndValidatedContracts(t *testing.T) {
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	fake := &creativeWriteFake{}
	mux := http.NewServeMux()
	(CreativeWrites{Writer: fake}).Install(mux)
	handler := host.Handler(mux)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{{"POST", "/v1/visual-workshop/projects/owned/asset-cards", `{"kind":"character","title":"人物"}`, 201}, {"PUT", "/v1/visual-workshop/projects/owned/asset-cards/card", `{"kind":"character","title":"人物","expected_revision":0}`, 200}, {"PUT", "/v1/visual-workshop/projects/owned/storyboard", `{"expected_revision":0,"shots":[]}`, 200}} {
		before := fake.calls
		if w := generationWriteCall(context.Background(), handler, tc.method, tc.path, tc.body, "one", false); w.Code != 403 || fake.calls != before {
			t.Fatal("missing CSRF accepted", w.Code)
		}
		if w := generationWriteCall(context.Background(), handler, tc.method, tc.path, tc.body, "one", true); w.Code != tc.status || fake.owner != "owner" || fake.project != "owned" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	before := fake.calls
	w := generationWriteCall(context.Background(), handler, "PUT", "/v1/visual-workshop/projects/owned/storyboard", `{"expected_revision":-1}`, "one", true)
	if w.Code != 422 || fake.calls != before {
		t.Fatal("invalid input reached writer", w.Code)
	}
	if !EditorFlush("PUT", "/v1/visual-workshop/projects/owned/storyboard") || EditorFlush("POST", "/v1/visual-workshop/projects/owned/asset-cards") {
		t.Fatal("editor stop boundary")
	}
	fake.after = func() { a.revoked = true }
	w = generationWriteCall(context.Background(), handler, "POST", "/v1/visual-workshop/projects/owned/asset-cards", `{"kind":"character","title":"late"}`, "late", true)
	if w.Code != 401 || strings.Contains(w.Body.String(), "created") {
		t.Fatal("late revoked result exposed", w.Code, w.Body.String())
	}
}

func (f *creativeWriteFake) PutLibraryCard(ctx context.Context, owner, id, request string, in project.CardImageUpdate, fresh func(context.Context) error) (json.RawMessage, error) {
	f.request = request
	return f.PutCardImages(ctx, owner, "", id, in, fresh)
}
