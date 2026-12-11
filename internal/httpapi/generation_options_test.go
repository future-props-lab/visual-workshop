package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type generationAuthority struct {
	revoked, revokeOnRead bool
	calls                 int
}

func (*generationAuthority) ApplicationID() string { return "dsh-visual-workshop" }
func (*generationAuthority) Exchange(context.Context, string) (client.Credentials, error) {
	panic("unexpected exchange")
}
func (*generationAuthority) Revoke(context.Context, string) error { return nil }
func (a *generationAuthority) Introspect(_ context.Context, token string) (client.Session, error) {
	if token != "synthetic-session" || a.revoked {
		return client.Session{}, &client.Error{Status: 401, Code: "unauthorized"}
	}
	return client.Session{ID: "session", Account: protocol.Account{ID: "owner", Role: "user", Active: true}, Expires: time.Now().Add(time.Hour).Unix()}, nil
}
func (a *generationAuthority) GenerationOptions(_ context.Context, token string) (protocol.GenerationOptions, error) {
	if token != "synthetic-session" {
		panic("wrong credential")
	}
	a.calls++
	a.revoked = a.revokeOnRead
	return protocol.GenerationOptions{Models: []protocol.GenerationOption{{ID: "owned-model", ProviderKind: "private-routing", Icon: "autodl", Kind: "video", WorkflowCapabilities: json.RawMessage(`{"minimum":9007199254740993,"whole":1.0}`), Sizes: []string{}, ReferenceMIMETypes: []string{}}}}, nil
}
func TestGenerationOptionsPreservePublicDTOAndRejectLateRevocation(t *testing.T) {
	a := &generationAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(GenerationOptions{Catalog: a}).Install(mux)
	handler := host.Handler(mux)
	call := func(signed bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:9361/v1/visual-workshop/generation-options", nil)
		if signed {
			r.AddCookie(&http.Cookie{Name: "dsh_visual_workshop_session", Value: "synthetic-session"})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call(false); w.Code != 401 || a.calls != 0 {
		t.Fatal(w.Code, a.calls)
	}
	w := call(true)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var out struct{ Models []map[string]json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Models) != 1 || len(out.Models[0]) != len(generationOptionFields) || strings.Contains(w.Body.String(), "private-routing") || !strings.Contains(w.Body.String(), "9007199254740993") || !strings.Contains(w.Body.String(), "1.0") || !strings.Contains(w.Body.String(), `"autodl"`) {
		t.Fatal(w.Body.String())
	}
	for _, name := range generationOptionFields {
		if _, ok := out.Models[0][name]; !ok {
			t.Fatal(name)
		}
	}
	a.revokeOnRead = true
	if w := call(true); w.Code != 401 || strings.Contains(w.Body.String(), "owned-model") {
		t.Fatal(w.Code, w.Body.String())
	}
}
