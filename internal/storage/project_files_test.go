package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func projectFilesFixture(t *testing.T) (*ProjectFiles, string, []byte) {
	t.Helper()
	ctx := context.Background()
	projects, files, db := fixtureAssets(t)
	p, e := projects.Create(ctx, "owner", "project-files", project.CreateInput{Title: "项目上传", Kind: "canvas"}, func(context.Context) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	img := image.NewNRGBA(image.Rect(0, 0, 640, 640))
	rand.New(rand.NewSource(91)).Read(img.Pix)
	var data bytes.Buffer
	png.Encode(&data, img)
	if data.Len() <= 1<<20 {
		t.Fatal("not multi-block")
	}
	return &ProjectFiles{DB: db, Projects: projects, Originals: files, StagingRoot: root}, p.ID, data.Bytes()
}
func projectInput(data []byte, id string) assetapi.ProjectUpload {
	return assetapi.ProjectUpload{RequestID: id, Filename: "上传样本.png", MIME: "image/png", Source: bytes.NewReader(data), ByteSize: int64(len(data)), MaxBytes: 200 << 20}
}
func projectFresh(context.Context) error { return nil }
func TestProjectFilesUploadOriginalReceiptAndReferences(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	ctx := context.Background()
	in := projectInput(data, "upload")
	file, e := s.UploadProject(ctx, "owner", p, in, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	if file.ProjectID == nil || *file.ProjectID != p || file.DisplayName != "上传样本" || file.IsReference {
		t.Fatal(file)
	}
	replay, e := s.UploadProject(ctx, "owner", p, in, projectFresh)
	if e != nil || replay != file { // pointer fields compare by value below
		if e != nil || replay.ID != file.ID {
			t.Fatal("replay", e, replay)
		}
	}
	fd, a, e := s.Originals.Content(ctx, "owner", file.ID)
	if e != nil {
		t.Fatal(e)
	}
	stored, e := io.ReadAll(fd)
	fd.Close()
	if e != nil || !bytes.Equal(stored, data) || a.ByteSize != int64(len(data)) {
		t.Fatal("original changed", e)
	}
	ordinary, e := s.Originals.UploadLibrary(ctx, "owner", assets.Upload{RequestID: "library", Filename: "公共原件.png", MIME: "image/png", Data: data, MaxBytes: 200 << 20})
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec(`INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,folder_id,display_name,revision,created_at,updated_at) VALUES('link','owner',?,?,NULL,'引用名称.png',7,?,?)`, p, ordinary.ID, stamp(), stamp())
	if e != nil {
		t.Fatal(e)
	}
	items, e := s.ProjectFiles(ctx, "owner", p, assets.LibraryQuery{Sort: "name"}, true, projectFresh)
	if e != nil || len(items) != 2 {
		t.Fatal("project list", e, items)
	}
	var linked assets.File
	for _, v := range items {
		if v.IsReference {
			linked = v
		}
	}
	if linked.ID != ordinary.ID || linked.ReferenceID == nil || *linked.ReferenceID != "link" || linked.DisplayName != "引用名称" || linked.Revision != 7 || linked.Source != "library" {
		t.Fatal("linked metadata", linked)
	}
	own, e := s.ProjectFiles(ctx, "owner", p, assets.LibraryQuery{}, false, projectFresh)
	if e != nil || len(own) != 1 || own[0].ID != file.ID {
		t.Fatal(e, own)
	}
	if _, e = s.ProjectFiles(ctx, "other", p, assets.LibraryQuery{}, true, projectFresh); e == nil {
		t.Fatal("foreign owner")
	}
	in.DisplayName = "changed"
	if _, e = s.UploadProject(ctx, "owner", p, in, projectFresh); e == nil {
		t.Fatal("changed request reused")
	}
	if _, e = s.DB.Exec(`UPDATE asset_visual_project_links SET project_id='other' WHERE id='link'`); e != nil {
		t.Fatal(e)
	}
	items, e = s.ProjectFiles(ctx, "owner", p, assets.LibraryQuery{}, true, projectFresh)
	if e != nil || len(items) != 1 {
		t.Fatal("historical link leaked", e, items)
	}
}
func TestProjectFilesConcurrentSingleOriginalAndUnknownReadOnly(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, e := s.UploadProject(ctx, "owner", p, projectInput(data, "same"), projectFresh)
			if e == nil {
				ids <- f.ID
			} else {
				var api *fault.Error
				if !errors.As(e, &api) || api.Code != "project_upload_unconfirmed" {
					t.Errorf("unexpected %v", e)
				}
			}
		}()
	}
	wg.Wait()
	close(ids)
	id := ""
	for v := range ids {
		if id != "" && id != v {
			t.Fatal("duplicate original")
		}
		id = v
	}
	var count int
	s.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets WHERE owner_user_id='owner' AND project_id=?`, p).Scan(&count)
	if count != 1 || id == "" {
		t.Fatal(count, id)
	}
	// A persisted writer without its live invocation never regains staging rights.
	info := projectUploadScope{Owner: "owner", Project: p, RequestID: "unknown", Filename: "上传样本.png", MIME: "image/png", Kind: "image", Name: "上传样本", Bytes: int64(len(data))}
	sum := sha256.Sum256(data)
	info.SHA256 = hex.EncodeToString(sum[:])
	if _, created, e := s.claimUpload(ctx, info); e != nil || !created {
		t.Fatal(e)
	}
	if _, e := s.UploadProject(ctx, "owner", p, projectInput(data, "unknown"), projectFresh); e == nil {
		t.Fatal("unknown restarted")
	}
	var again int
	s.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&again)
	if again != 1 {
		t.Fatal("unknown staged a second original", again)
	}
}
func TestProjectFilesFoldersFencesIgnoreAndLateRevocation(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	ctx := context.Background()
	_, e := s.DB.Exec(`INSERT INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES('folder','owner',?,NULL,'项目目录',0,?,?)`, p, stamp(), stamp())
	if e != nil {
		t.Fatal(e)
	}
	folders, e := s.ProjectFolders(ctx, "owner", p, projectFresh)
	if e != nil || len(folders) != 1 || folders[0].ProjectID == nil {
		t.Fatal(e, folders)
	}
	in := projectInput(data, "folder")
	folder := "folder"
	in.FolderID = &folder
	f, e := s.UploadProject(ctx, "owner", p, in, projectFresh)
	if e != nil || f.FolderID == nil {
		t.Fatal(e, f)
	}
	items, e := s.ProjectFiles(ctx, "owner", p, assets.LibraryQuery{FolderID: &folder}, true, projectFresh)
	if e != nil || len(items) != 1 {
		t.Fatal(e, items)
	}
	bad := "other"
	in.RequestID = "wrong-folder"
	in.FolderID = &bad
	if _, e = s.UploadProject(ctx, "owner", p, in, projectFresh); e == nil {
		t.Fatal("foreign folder")
	}
	// A real SQLite ignored metadata INSERT cannot create a completed receipt.
	_, e = s.DB.Exec(`CREATE TRIGGER ignore_project_file BEFORE INSERT ON visual_assets BEGIN SELECT RAISE(IGNORE); END`)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.UploadProject(ctx, "owner", p, projectInput(data, "ignored"), projectFresh); e == nil {
		t.Fatal("ignored metadata acknowledged")
	}
	var published int
	s.DB.QueryRow(`SELECT COUNT(*) FROM asset_upload_receipts WHERE result LIKE '%"State":"published"%'`).Scan(&published)
	if published != 1 {
		t.Fatal("false receipt", published)
	}
	s.DB.Exec(`DROP TRIGGER ignore_project_file`)
	var checks int
	fresh := func(context.Context) error {
		checks++
		if checks >= 5 {
			return fault.New(401, "unauthorized", "revoked")
		}
		return nil
	}
	if _, e = s.UploadProject(ctx, "owner", p, projectInput(data, "revoked"), fresh); e == nil {
		t.Fatal("late revocation published")
	}
	var total int
	s.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&total)
	if total != 1 {
		t.Fatal("revocation leaked metadata", total)
	}
	_, e = s.DB.Exec(`UPDATE asset_reference_sets SET deleted=1 WHERE service_id='visual' AND resource_kind='canvas' AND resource_id=?`, p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.UploadProject(ctx, "owner", p, projectInput(data, "deleted"), projectFresh); e == nil {
		t.Fatal("deleted project writable")
	}
}

type projectFilesAuthority struct{ revoked atomic.Bool }

func (*projectFilesAuthority) ApplicationID() string { return "dsh-visual-workshop" }
func (*projectFilesAuthority) Exchange(context.Context, string) (client.Credentials, error) {
	return client.Credentials{}, errors.New("unused")
}
func (a *projectFilesAuthority) Introspect(context.Context, string) (client.Session, error) {
	if a.revoked.Load() {
		return client.Session{}, &client.Error{Status: 401, Code: "unauthorized"}
	}
	return client.Session{ID: "session", Expires: time.Now().Unix() + 3600, Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, nil
}
func (*projectFilesAuthority) Revoke(context.Context, string) error { return nil }
func projectFilesHTTP(t *testing.T, s *ProjectFiles) (http.Handler, *projectFilesAuthority) {
	t.Helper()
	authority := &projectFilesAuthority{}
	host, e := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: []byte(strings.Repeat("s", 32))})
	if e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	(assetapi.Library{Store: s.Originals, Projects: s}).Install(mux)
	(assetapi.Content{Store: s.Originals}).Install(mux)
	return host.Handler(mux), authority
}
func projectHTTPCall(h http.Handler, method, path, ct, id string, body io.Reader, csrf bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9361"+path, body)
	r.AddCookie(&http.Cookie{Name: "dsh_visual_workshop_session", Value: "session"})
	r.Header.Set("Origin", "http://127.0.0.1:9361")
	r.Header.Set("Content-Type", ct)
	r.Header.Set("X-FPL-Operation-ID", id)
	if csrf {
		mac := hmac.New(sha256.New, []byte(strings.Repeat("s", 32)))
		mac.Write([]byte("session"))
		r.Header.Set("X-CSRF-Token", hex.EncodeToString(mac.Sum(nil)))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func projectMultipart(t *testing.T, data []byte, project, name string) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("project_id", project)
	f, e := w.CreateFormFile("upload", name)
	if e != nil {
		t.Fatal(e)
	}
	f.Write(data)
	w.Close()
	return b.Bytes(), w.FormDataContentType()
}
func TestProjectFilesPublicHTTPStreamsPNGAndKeepsOrdinaryLibrary(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	h, authority := projectFilesHTTP(t, s)
	body, ct := projectMultipart(t, data, p, "真实图片.png")
	w := projectHTTPCall(h, "POST", "/v1/files", ct, "http-upload", bytes.NewReader(body), true)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var f assets.File
	json.Unmarshal(w.Body.Bytes(), &f)
	if f.ProjectID == nil || f.DisplayName != "真实图片" || w.Header().Get("X-FPL-Operation-ID") != "http-upload" {
		t.Fatal(f)
	}
	for _, path := range []string{"/v1/files?project_id=" + p, "/v1/file-folders?project_id=" + p} {
		w = projectHTTPCall(h, "GET", path, "", "", nil, false)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	w = projectHTTPCall(h, "GET", "/v1/files/"+f.ID+"/content", "", "", nil, false)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatal("content", w.Code)
	}
	w = projectHTTPCall(h, "POST", "/v1/files", ct, "no-csrf", bytes.NewReader(body), false)
	if w.Code != 403 {
		t.Fatal("csrf", w.Code)
	}
	ordinary, ct := projectMultipart(t, data, "", "ordinary.png")
	w = projectHTTPCall(h, "POST", "/v1/files", ct, "ordinary", bytes.NewReader(ordinary), true)
	if w.Code != 200 {
		t.Fatal("ordinary changed", w.Code, w.Body.String())
	}
	w = projectHTTPCall(h, "GET", "/v1/files", "", "", nil, false)
	var list struct{ Items []assets.File }
	json.Unmarshal(w.Body.Bytes(), &list)
	if w.Code != 200 || len(list.Items) != 1 || list.Items[0].ProjectID != nil {
		t.Fatal("ordinary scope changed", w.Code, list)
	}
	authority.revoked.Store(true)
	w = projectHTTPCall(h, "GET", "/v1/files?project_id="+p, "", "", nil, false)
	if w.Code != 401 || strings.Contains(w.Body.String(), f.ID) {
		t.Fatal("revoked list exposed", w.Code)
	}
}
func TestProjectFilesPublicHTTPActualMP4Original(t *testing.T) {
	tools := os.Getenv("FPL_TEST_MEDIA_TOOL_DIRECTORY")
	if tools == "" {
		t.Skip("explicit synthetic ffmpeg tool directory required")
	}
	s, p, _ := projectFilesFixture(t)
	path := filepath.Join(t.TempDir(), "source.mp4")
	cmd := exec.Command(filepath.Join(tools, "ffmpeg"), "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x480:rate=30", "-t", "4", "-c:v", "libx264", "-crf", "8", "-pix_fmt", "yuv420p", "-y", path)
	if data, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(data))
	}
	data, e := os.ReadFile(path)
	if e != nil || len(data) <= 1<<20 {
		t.Fatal("MP4 must exceed one block", len(data), e)
	}
	h, _ := projectFilesHTTP(t, s)
	body, ct := projectMultipart(t, data, p, "源视频.mp4")
	w := projectHTTPCall(h, "POST", "/v1/files", ct, "mp4", bytes.NewReader(body), true)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var f assets.File
	json.Unmarshal(w.Body.Bytes(), &f)
	if f.Kind != "video" || f.MIMEType != "video/mp4" {
		t.Fatal(f)
	}
	w = projectHTTPCall(h, "GET", "/v1/files/"+f.ID+"/content", "", "", nil, false)
	if w.Code != 200 || sha256.Sum256(w.Body.Bytes()) != sha256.Sum256(data) {
		t.Fatal("MP4 original mismatch", w.Code)
	}
}

func TestProjectFilesInterruptedStageReopenAndInputLimits(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	ctx := context.Background()
	in := projectInput(data, "interrupted")
	sha := sha256.Sum256(data)
	scope := projectUploadScope{Owner: "owner", Project: p, RequestID: in.RequestID, Filename: in.Filename, MIME: in.MIME, Kind: "image", Name: "上传样本", SHA256: hex.EncodeToString(sha[:]), Bytes: int64(len(data))}
	if _, created, e := s.claimUpload(ctx, scope); e != nil || !created {
		t.Fatal(e)
	}
	input, e := os.CreateTemp(t.TempDir(), "source")
	if e != nil {
		t.Fatal(e)
	}
	input.Write(data)
	defer input.Close()
	lease, e := s.Originals.PrepareOriginal(ctx, assets.OriginalRequest{Owner: "owner", RequestID: scope.receiptID(), Filename: in.Filename, MIME: in.MIME, SHA256: scope.SHA256, ByteSize: scope.Bytes, MaxBytes: 200 << 20, Placement: assets.Asset{ProjectID: sql.NullString{String: p, Valid: true}}}, input)
	if e != nil {
		t.Fatal(e)
	}
	original := lease.Record()
	original.DisplayName = scope.Name
	if e = s.stageUpload(ctx, scope, original); e != nil {
		t.Fatal(e)
	}
	lease.Close()
	var seq int
	var dbName, dbPath string
	if e = s.DB.QueryRow(`PRAGMA database_list`).Scan(&seq, &dbName, &dbPath); e != nil {
		t.Fatal(e)
	}
	s.DB.Close()
	db, e := sqlite.Open(ctx, dbPath, false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	files, e := assets.New(ctx, db, filepath.Dir(dbPath), assets.PolicyDeclaration{Service: "visual", Policy: project.ReferencePolicy{}})
	if e != nil {
		t.Fatal(e)
	}
	s.DB = db
	s.Originals = files
	if _, e = s.UploadProject(ctx, "owner", p, in, projectFresh); e == nil {
		t.Fatal("staged input regained physical writer")
	}
	stored, e := projectUploadRead(ctx, s.DB, scope)
	if e != nil || stored == nil || stored.State != "staged" || stored.Original.ID != original.ID {
		t.Fatal("unknown evidence changed", e)
	}
	if _, e = s.Originals.Describe(ctx, "owner", original.ID); e == nil {
		t.Fatal("staged original publicly published")
	}
	for _, modify := range []func(*assetapi.ProjectUpload){func(i *assetapi.ProjectUpload) { i.Source = bytes.NewReader([]byte("bad")); i.ByteSize = 3 }, func(i *assetapi.ProjectUpload) { i.ByteSize = 0 }, func(i *assetapi.ProjectUpload) { i.ByteSize = 201 << 20 }, func(i *assetapi.ProjectUpload) { i.Filename = "bad.exe" }} {
		bad := projectInput(data, "bad")
		modify(&bad)
		if _, e = s.UploadProject(ctx, "owner", p, bad, projectFresh); e == nil {
			t.Fatal("invalid file accepted")
		}
	}
}

func TestProjectFilesReceiptLookupIsScopedReadOnlyAndSHAValidated(t *testing.T) {
	s, p, data := projectFilesFixture(t)
	ctx := context.Background()
	in := projectInput(data, "status")
	file, e := s.UploadProject(ctx, "owner", p, in, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	status, e := s.ProjectUploadReceipt(ctx, "owner", p, "status", projectFresh)
	if e != nil || status.State != "completed" || status.File == nil || status.File.ID != file.ID {
		t.Fatal(status, e)
	}
	if _, e = s.ProjectUploadReceipt(ctx, "other", p, "status", projectFresh); e == nil {
		t.Fatal("foreign receipt")
	}
	another, e := s.Projects.Create(ctx, "owner", "other-status-project", project.CreateInput{Title: "other", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ProjectUploadReceipt(ctx, "owner", another.ID, "status", projectFresh); e == nil {
		t.Fatal("project mismatch receipt")
	}
	sha := sha256.Sum256(data)
	scope := projectUploadScope{Owner: "owner", Project: p, RequestID: "unknown-status", Filename: in.Filename, MIME: in.MIME, Kind: "image", Name: "上传样本", SHA256: hex.EncodeToString(sha[:]), Bytes: int64(len(data))}
	if _, created, e := s.claimUpload(ctx, scope); e != nil || !created {
		t.Fatal(e)
	}
	status, e = s.ProjectUploadReceipt(ctx, "owner", p, "unknown-status", projectFresh)
	if e != nil || status.State != "pending" || status.File != nil {
		t.Fatal(status, e)
	}
	h, _ := projectFilesHTTP(t, s)
	w := projectHTTPCall(h, "GET", "/v1/file-uploads/status?project_id="+p, "", "", nil, false)
	if w.Code != 200 || strings.Contains(w.Body.String(), "StorageKey") || !strings.Contains(w.Body.String(), `"state":"completed"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = projectHTTPCall(h, "GET", "/v1/file-uploads/not-sent?project_id="+p, "", "", nil, false)
	if w.Code != 404 {
		t.Fatal("missing falsely declared complete", w.Code)
	}
	var count int
	s.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&count)
	if count != 1 {
		t.Fatal("read lookup published", count)
	}
}
