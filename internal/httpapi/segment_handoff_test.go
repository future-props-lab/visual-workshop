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
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"github.com/google/uuid"
)

type segmentHTTPFixture struct {
	reads, writes int
	owner, source string
	after         func()
}

func (f *segmentHTTPFixture) Targets(ctx context.Context, a apphost.ConnectedAccount) ([]map[string]any, error) {
	f.reads++
	f.owner = a.OwnerID
	f.source = a.SourceAccount
	return []map[string]any{{"project_id": "chosen", "revision": 0}}, nil
}
func (f *segmentHTTPFixture) Target(ctx context.Context, a apphost.ConnectedAccount, id string) (map[string]any, error) {
	f.reads++
	return map[string]any{"project_id": id, "revision": 0}, nil
}
func (f *segmentHTTPFixture) Status(ctx context.Context, a apphost.ConnectedAccount, s protocol.SegmentHandoff) (storage.SegmentReceipt, error) {
	f.reads++
	f.owner = a.OwnerID
	f.source = a.SourceAccount
	if f.after != nil {
		f.after()
	}
	return storage.SegmentReceipt{State: "commit", AssetIDs: []string{"private-copy"}}, nil
}
func (f *segmentHTTPFixture) Prepare(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error) {
	f.writes++
	return storage.SegmentReceipt{}, nil
}
func (f *segmentHTTPFixture) Commit(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error) {
	f.writes++
	return storage.SegmentReceipt{}, nil
}
func (f *segmentHTTPFixture) Abort(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error) {
	f.writes++
	return storage.SegmentReceipt{}, nil
}
func (f *segmentHTTPFixture) Stage(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff, protocol.SegmentManifest, int, *os.File) (assets.VisualSegmentBatch, error) {
	f.writes++
	return assets.VisualSegmentBatch{}, nil
}

func TestSegmentHTTPRequiresExplicitIndependentGrantAndStatusCannotReplayOrLeakAfterRevocation(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	os.Chmod(root, 0700)
	authority := &generationWriteAuthority{}
	host, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: []byte(strings.Repeat("s", 32))})
	if e != nil {
		t.Fatal(e)
	}
	connections, e := apphost.NewApplicationConnections(root, authority.ApplicationID(), "http://127.0.0.1:9361", host.BackgroundJobs(), CanonicalSegmentConnection)
	if e != nil {
		t.Fatal(e)
	}
	fixture := &segmentHTTPFixture{}
	mux := http.NewServeMux()
	(SegmentHandoffs{Connections: connections, Editors: &apphost.EditorBarrier{}, Records: fixture, Root: root}).Install(mux)
	h := host.Handler(mux)
	approval := `{"name":"explicit isolated grant","source_application":"dsh-video-editor","source_origin":"http://127.0.0.1:18594","source_account_id":"separate-source","scope":{"purpose":"video.segment-handoff","project_ids":["chosen"],"allow_new":false}}`
	w := generationWriteCall(context.Background(), h, "POST", "/v1/app/connections", approval, "", true)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var grant apphost.ConnectionReceipt
	if json.Unmarshal(w.Body.Bytes(), &grant) != nil || grant.Credential == "" {
		t.Fatal(w.Body.String())
	}
	zero := int64(0)
	scope := protocol.SegmentHandoff{SourceProject: "source-project", Task: uuid.NewString(), ManifestSHA: strings.Repeat("a", 64), Target: protocol.SegmentTarget{Project: "chosen", Expected: &zero}}
	digest, _ := scope.Digest()
	raw, _ := json.Marshal(scope)
	base := "/_internal/v1/video-segment-handoffs/" + scope.Task + "/" + digest
	call := func(operation string, change func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:9361"+base+"/"+operation, strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+grant.Credential)
		r.Header.Set("X-FPL-Source-Account", grant.SourceAccount)
		if change != nil {
			change(r)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	for _, header := range []string{"Cookie", "Origin", "Sec-Fetch-Site"} {
		w = call("status", func(r *http.Request) { r.Header.Set(header, "browser") })
		if w.Code != 403 || fixture.reads != 0 {
			t.Fatal("browser credential entered private route", header, w.Code, w.Body.String())
		}
	}
	w = call("status", func(r *http.Request) { r.Header.Set("X-FPL-Source-Account", "unapproved-source") })
	if w.Code != 403 || fixture.reads != 0 {
		t.Fatal("source identity rebound", w.Code)
	}
	w = call("status", nil)
	if w.Code != 200 || fixture.reads != 1 || fixture.writes != 0 || fixture.owner != "owner" || fixture.source != "separate-source" {
		t.Fatal(w.Code, w.Body.String(), fixture)
	}
	w = call("commit", func(r *http.Request) { r.Header.Set("X-FPL-Editor-Session", "pretend-saved-editor") })
	if w.Code != 409 || fixture.writes != 0 {
		t.Fatal("incoming write bypassed save barrier", w.Code, w.Body.String())
	}
	fixture.after = func() { authority.revoked = true }
	w = call("status", nil)
	if w.Code != 401 || strings.Contains(w.Body.String(), "private-copy") || fixture.writes != 0 {
		t.Fatal("late revocation disclosed receipt", w.Code, w.Body.String())
	}
}
