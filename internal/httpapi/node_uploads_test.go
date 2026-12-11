package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type nodeUploadFake struct {
	calls          int
	in             project.MaterialUpload
	owner, project string
	read           func()
}

func (f *nodeUploadFake) Material(ctx context.Context, owner, id string, in project.MaterialUpload, fresh func(context.Context) error) (project.Canvas, error) {
	f.calls++
	f.owner = owner
	f.project = id
	f.in = in
	raw, e := io.ReadAll(io.NewSectionReader(in.Source, 0, in.ByteSize))
	if e != nil || string(raw) != "synthetic exact file" {
		panic("wrong upload")
	}
	if f.read != nil {
		f.read()
	}
	return project.Canvas{ProjectID: id, Revision: 1}, nil
}
func (f *nodeUploadFake) Status(ctx context.Context, owner, id, request string, fresh func(context.Context) error) (project.MaterialUploadStatus, error) {
	f.calls++
	if f.read != nil {
		f.read()
	}
	return project.MaterialUploadStatus{RequestID: request, State: "completed", Canvas: &project.Canvas{ProjectID: id, Revision: 1}}, nil
}
func nodeUploadHandler(t *testing.T, f *nodeUploadFake) (http.Handler, *generationWriteAuthority) {
	t.Helper()
	a := &generationWriteAuthority{}
	h, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: a, SessionSecret: []byte(strings.Repeat("s", 32))})
	if e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	(NodeUploads{Service: f}).Install(mux)
	return h.Handler(mux), a
}
func nodeUploadCall(t *testing.T, h http.Handler, csrf bool, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var raw bytes.Buffer
	m := multipart.NewWriter(&raw)
	part, _ := m.CreateFormFile("file", "镜头.mp4")
	part.Write([]byte("synthetic exact file"))
	for k, v := range fields {
		m.WriteField(k, v)
	}
	m.Close()
	r := httptest.NewRequest("POST", "http://127.0.0.1:9361/v1/visual-workshop/projects/owned/node-uploads", &raw)
	r.Header.Set("Content-Type", m.FormDataContentType())
	r.Header.Set("Origin", "http://127.0.0.1:9361")
	r.Header.Set("X-FPL-Operation-ID", "one-explicit-upload")
	r.AddCookie(&http.Cookie{Name: "dsh_visual_workshop_session", Value: "synthetic-session"})
	if csrf {
		mac := hmac.New(sha256.New, []byte(strings.Repeat("s", 32)))
		mac.Write([]byte("session"))
		r.Header.Set("X-CSRF-Token", hex.EncodeToString(mac.Sum(nil)))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestNodeUploadHTTPUsesBrowserCSRFExactFormAndFreshResult(t *testing.T) {
	f := &nodeUploadFake{}
	h, a := nodeUploadHandler(t, f)
	fields := map[string]string{"expected_revision": "0.0", "x": "12.5", "y": "-24", "category_id": "shots", "group": "ordered"}
	if w := nodeUploadCall(t, h, false, fields); w.Code != 403 || f.calls != 0 {
		t.Fatal(w.Code, f.calls)
	}
	w := nodeUploadCall(t, h, true, fields)
	if w.Code != 200 || f.calls != 1 || f.owner != "owner" || f.project != "owned" || f.in.X != 12.5 || f.in.Y != -24 || f.in.Expected != 0 || f.in.RequestID != "one-explicit-upload" || f.in.Group != "ordered" || w.Header().Get("X-FPL-Operation-ID") != "one-explicit-upload" {
		t.Fatal(w.Code, w.Body.String(), f.in)
	}
	f.read = func() { a.revoked = true }
	if w = nodeUploadCall(t, h, true, fields); w.Code != 401 || strings.Contains(w.Body.String(), `"revision":1`) {
		t.Fatal("late revoke", w.Code, w.Body.String())
	}
}
func TestNodeUploadHTTPRejectsUnmigratedPrevisBeforeOriginal(t *testing.T) {
	f := &nodeUploadFake{}
	h, _ := nodeUploadHandler(t, f)
	w := nodeUploadCall(t, h, true, map[string]string{"expected_revision": "0", "previs": `{"request_id":"explicit"}`})
	if w.Code != 503 || f.calls != 0 || !strings.Contains(w.Body.String(), "previs_publication_unavailable") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestNodeUploadFormIntegerUsesSourceStringRules(t *testing.T) {
	for _, value := range []string{"00", "+0", "0.0"} {
		t.Run(value, func(t *testing.T) {
			f := &nodeUploadFake{}
			h, _ := nodeUploadHandler(t, f)
			w := nodeUploadCall(t, h, true, map[string]string{"expected_revision": value})
			if w.Code != 200 || f.in.Expected != 0 {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	f := &nodeUploadFake{}
	h, _ := nodeUploadHandler(t, f)
	w := nodeUploadCall(t, h, true, map[string]string{"expected_revision": "0e0"})
	if w.Code != 422 || f.calls != 0 {
		t.Fatal("JSON exponent accepted as form integer", w.Code)
	}
}
