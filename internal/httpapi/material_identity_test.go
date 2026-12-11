package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type cardLinksFake struct {
	calls int
	owner string
	read  func()
}

func (f *cardLinksFake) AssetCardLinks(ctx context.Context, owner string, ids []string) (project.AssetCardLinks, error) {
	f.calls++
	f.owner = owner
	if f.read != nil {
		f.read()
	}
	return project.AssetCardLinks{Items: []project.AssetCardLink{{AssetID: ids[0], CardIDs: []string{"owned-card"}}}}, nil
}
func TestMaterialIdentityHTTPChecksCSRFAndLateRevocation(t *testing.T) {
	a := &generationWriteAuthority{}
	h, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if e != nil {
		t.Fatal(e)
	}
	f := &cardLinksFake{}
	mux := http.NewServeMux()
	(MaterialIdentity{Records: f}).Install(mux)
	handler := h.Handler(mux)
	const path = "/v1/visual-workshop/asset-card-links"
	const body = `{"asset_ids":["owned-asset"]}`
	if w := generationWriteCall(context.Background(), handler, "POST", path, body, "", false); w.Code != 403 || f.calls != 0 {
		t.Fatal(w.Code, f.calls)
	}
	if w := generationWriteCall(context.Background(), handler, "POST", path, body, "", true); w.Code != 200 || f.owner != "owner" || !strings.Contains(w.Body.String(), "owned-card") {
		t.Fatal(w.Code, w.Body.String())
	}
	f.read = func() { a.revoked = true }
	if w := generationWriteCall(context.Background(), handler, "POST", path, body, "", true); w.Code != 401 || strings.Contains(w.Body.String(), "owned-card") {
		t.Fatal("late revoked body", w.Code, w.Body.String())
	}
}
