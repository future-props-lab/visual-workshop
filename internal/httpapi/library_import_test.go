package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type libraryWriteProbe struct {
	ProjectAssetLinkRecords
	calls      int
	owner, key string
	input      storage.LibraryImportInput
	after      func()
}

func (f *libraryWriteProbe) ImportToLibrary(ctx context.Context, owner, request string, input storage.LibraryImportInput, fresh func(context.Context) error) ([]assets.File, error) {
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	f.calls++
	f.owner, f.key, f.input = owner, request, input
	if f.after != nil {
		f.after()
	}
	return []assets.File{{ID: "owned", Source: "library"}}, nil
}

func TestLibraryImportRequiresASignedSessionAndReturnsAnOwnedReceipt(t *testing.T) {
	a := &generationWriteAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	f := &libraryWriteProbe{}
	mux := http.NewServeMux()
	(ProjectAssets{Records: f}).Install(mux)
	h := host.Handler(mux)
	const path = "/v1/file-library/asset-imports"
	const body = `{"source_project_id":"p","asset_ids":["a","b"],"display_names":{"a":"封面"},"folder_id":"f"}`
	call := func(content, key string, csrf bool) (int, string, string) {
		w := generationWriteCall(t.Context(), h, "POST", path, content, key, csrf)
		return w.Code, w.Body.String(), w.Header().Get("X-FPL-Operation-ID")
	}
	if code, _, _ := call(body, "one", false); code != 403 || f.calls != 0 {
		t.Fatal("missing CSRF", code)
	}
	if code, _, _ := call(`{"owner_user_id":"foreign","source_project_id":"p","asset_ids":["a"]}`, "one", true); code != 422 || f.calls != 0 {
		t.Fatal("unexpected body", code)
	}
	if code, got, key := call(body, "one", true); code != 200 || key != "one" || !strings.Contains(got, `"items":[{"id":"owned"`) || f.calls != 1 || f.owner != "owner" || f.key != "one" || f.input.SourceProjectID != "p" || f.input.DisplayNames["a"] != "封面" || f.input.FolderID == nil || *f.input.FolderID != "f" {
		t.Fatal("round-trip", code, got, key)
	}
	f.after = func() { a.revoked = true }
	if code, got, _ := call(body, "two", true); code != 401 || strings.Contains(got, "owned") {
		t.Fatal("late revocation", code, got)
	}
}
