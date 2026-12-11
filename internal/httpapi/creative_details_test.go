package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

type detailFixture struct {
	calls []string
	after func()
}

func (f *detailFixture) read(kind, owner, project, id string) json.RawMessage {
	f.calls = append(f.calls, strings.Join([]string{kind, owner, project, id}, ":"))
	if f.after != nil {
		f.after()
	}
	return json.RawMessage(`{"private_detail":"synthetic"}`)
}
func (f *detailFixture) Card(_ context.Context, owner, project, id string) (json.RawMessage, error) {
	return f.read("card", owner, project, id), nil
}
func (f *detailFixture) CreationLinks(_ context.Context, owner, project string) (json.RawMessage, error) {
	return f.read("links", owner, project, ""), nil
}
func (f *detailFixture) PrevisScenes(_ context.Context, owner, project string) ([]json.RawMessage, error) {
	return []json.RawMessage{f.read("scenes", owner, project, "")}, nil
}
func (f *detailFixture) PrevisScene(_ context.Context, owner, project, id string) (json.RawMessage, error) {
	return f.read("scene", owner, project, id), nil
}
func (f *detailFixture) NodeOutputs(_ context.Context, owner, project, node string, page, size int) (json.RawMessage, error) {
	return f.read("outputs", owner, project, node), nil
}
func (f *detailFixture) NodeOutput(_ context.Context, owner, project, node, id string) (json.RawMessage, error) {
	return f.read("output", owner, project, node+":"+id), nil
}

func detailHandler(t *testing.T, f *detailFixture) (http.Handler, *generationWriteAuthority) {
	t.Helper()
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(CreativeDetails{Records: f}).Install(mux)
	return host.Handler(mux), a
}

func TestCreativeDetailsHTTPRoutesRequireCurrentAccountAndWithholdRevokedRead(t *testing.T) {
	for _, test := range []struct{ path, want string }{
		{"/asset-cards/c", "card:owner::c"},
		{"/projects/p/asset-cards/c", "card:owner:p:c"},
		{"/projects/p/creation-links", "links:owner:p:"},
		{"/projects/p/previs-scenes", "scenes:owner:p:"},
		{"/projects/p/previs-scenes/s", "scene:owner:p:s"},
		{"/projects/p/nodes/n/outputs?page=2&page_size=3", "outputs:owner:p:n"},
		{"/projects/p/nodes/n/outputs/o", "output:owner:p:n:o"},
	} {
		t.Run(test.path, func(t *testing.T) {
			f := &detailFixture{}
			h, a := detailHandler(t, f)
			path := "/v1/visual-workshop" + test.path
			r := httptest.NewRequest("GET", "http://127.0.0.1:9361"+path, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 401 || len(f.calls) != 0 {
				t.Fatal("anonymous read", w.Code, f.calls)
			}
			w = generationWriteCall(context.Background(), h, "GET", path, "", "", false)
			if w.Code != 200 || len(f.calls) != 1 || f.calls[0] != test.want {
				t.Fatal("incorrect account or route", w.Code, f.calls)
			}
			f.after = func() { a.revoked = true }
			w = generationWriteCall(context.Background(), h, "GET", path, "", "", false)
			if w.Code != 401 || strings.Contains(w.Body.String(), "private_detail") {
				t.Fatal("late revoked detail exposed", w.Code, w.Body.String())
			}
		})
	}
}
