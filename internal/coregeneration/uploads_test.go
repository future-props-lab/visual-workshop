package coregeneration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

type uploadJournalFixture struct {
	mu        sync.Mutex
	rows      map[string]UploadRecord
	loseAdmit bool
	losePhase string
}

func cloneUpload(r UploadRecord) UploadRecord {
	raw, _ := json.Marshal(r)
	var result UploadRecord
	json.Unmarshal(raw, &result)
	return result
}
func (j *uploadJournalFixture) Admit(_ context.Context, in UploadInput) (UploadRecord, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if old, ok := j.rows[in.Key()]; ok {
		return cloneUpload(old), false, nil
	}
	r := UploadRecord{Input: in, Phase: "prepared"}
	j.rows[in.Key()] = r
	if j.loseAdmit {
		return r, true, &sqlite.CommitError{Cause: errors.New("lost admission ack")}
	}
	return cloneUpload(r), true, nil
}
func (j *uploadJournalFixture) Read(_ context.Context, key string) (UploadRecord, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.rows[key]
	if !ok {
		return r, errors.New("absent")
	}
	return cloneUpload(r), nil
}
func (j *uploadJournalFixture) CompareAndSwap(_ context.Context, old, next UploadRecord) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !reflect.DeepEqual(j.rows[old.Input.Key()], old) || next.Sequence != old.Sequence+1 {
		return errors.New("CAS conflict")
	}
	j.rows[old.Input.Key()] = cloneUpload(next)
	if j.losePhase == next.Phase {
		j.losePhase = ""
		return &sqlite.CommitError{Cause: errors.New("lost phase ack")}
	}
	return nil
}

type uploadOriginalFixture struct {
	path string
	fact UploadOriginal
	deny bool
}

func (o *uploadOriginalFixture) Open(_ context.Context, _ UploadInput) (*os.File, UploadOriginal, error) {
	if o.deny {
		return nil, o.fact, errors.New("not currently linked")
	}
	f, e := os.Open(o.path)
	return f, o.fact, e
}
func (o *uploadOriginalFixture) Check(context.Context, UploadInput) (UploadOriginal, error) {
	if o.deny {
		return o.fact, errors.New("not currently linked")
	}
	return o.fact, nil
}

type uploadHTTPFixture struct {
	mu                                sync.Mutex
	data                              []byte
	resource                          *protocol.Resource
	begins, appends, finishes         int
	loseBegin, loseAppend, loseFinish bool
	revokeAt                          string
	revoked                           bool
	mutate                            func()
	wrongResource                     bool
}

func (f *uploadHTTPFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v1/identity/introspect" {
		if f.revoked {
			w.WriteHeader(401)
			w.Write([]byte(`{"code":"unauthorized","detail":"revoked"}`))
			return
		}
		var identity struct{ Session string }
		json.NewDecoder(r.Body).Decode(&identity)
		sessionID := "browser-session"
		if identity.Session == "replacement-token" {
			sessionID = "replacement-session"
		}
		json.NewEncoder(w).Encode(client.Session{Account: protocol.Account{ID: "owner", Role: "user", Active: true}, ID: sessionID, Expires: time.Now().Add(time.Hour).Unix()})
		return
	}
	var request struct {
		Session, Method string
		Params          json.RawMessage
	}
	if json.NewDecoder(r.Body).Decode(&request) != nil || (request.Session != "browser-token" && request.Session != "replacement-token") {
		w.WriteHeader(400)
		return
	}
	var output any
	switch request.Method {
	case "resource.upload.begin":
		f.begins++
		output = protocol.UploadProgress{ID: "upload"}
		if f.revokeAt == "begin" {
			f.revoked = true
		}
		if f.loseBegin {
			f.loseBegin = false
			w.WriteHeader(503)
			return
		}
	case "resource.upload.append":
		var p struct {
			ID     string
			Offset int64
			Data   string `json:"data_base64"`
		}
		json.Unmarshal(request.Params, &p)
		part, _ := base64.StdEncoding.DecodeString(p.Data)
		if p.ID != "upload" || p.Offset != int64(len(f.data)) || len(part) > UploadChunkBytes {
			w.WriteHeader(409)
			return
		}
		f.appends++
		f.data = append(f.data, part...)
		output = protocol.UploadProgress{ID: "upload", Offset: int64(len(f.data))}
		if f.mutate != nil {
			f.mutate()
			f.mutate = nil
		}
		if f.revokeAt == "append" {
			f.revoked = true
		}
		if f.loseAppend {
			f.loseAppend = false
			w.WriteHeader(503)
			return
		}
	case "resource.upload.status":
		output = protocol.UploadProgress{ID: "upload", Offset: int64(len(f.data)), Completed: f.resource != nil}
	case "resource.upload.finish":
		f.finishes++
		sum := sha256.Sum256(f.data)
		resource := protocol.Resource{ID: "resource", ApplicationID: ApplicationID, Name: "中文 original.bin", MIMEType: "application/octet-stream", ByteSize: int64(len(f.data)), SHA256: hex.EncodeToString(sum[:])}
		if f.wrongResource {
			resource.SHA256 = strings.Repeat("0", 64)
		}
		f.resource = &resource
		output = resource
		if f.revokeAt == "finish" {
			f.revoked = true
		}
		if f.loseFinish {
			f.loseFinish = false
			w.WriteHeader(503)
			return
		}
	case "resource.find":
		output = f.resource
	default:
		w.WriteHeader(400)
		return
	}
	json.NewEncoder(w).Encode(output)
}
func uploadsFixture(t *testing.T) (*Uploads, UploadInput, []byte, *uploadJournalFixture, *uploadHTTPFixture, *uploadOriginalFixture) {
	t.Helper()
	data := bytes.Repeat([]byte{1, 2, 3, 4, 5}, (2<<20)/5+5)
	sum := sha256.Sum256(data)
	input := UploadInput{Owner: "owner", Project: "project", Application: ApplicationID, AssetID: "asset", Revision: 7, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Name: "中文 original.bin", MIME: "application/octet-stream", Authorization: apphost.JobAuthorization{AccountID: "owner", OwnerID: "owner", Role: "user", SessionID: "browser-session"}}
	path := filepath.Join(t.TempDir(), "original")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	originals := &uploadOriginalFixture{path: path, fact: UploadOriginal{input.Owner, input.Project, input.AssetID, input.Revision, input.Bytes, input.Name, input.MIME}}
	journal := &uploadJournalFixture{rows: map[string]UploadRecord{}}
	httpFixture := &uploadHTTPFixture{}
	server := httptest.NewServer(http.HandlerFunc(httpFixture.serve))
	t.Cleanup(server.Close)
	core, err := client.New(server.URL, ApplicationID, strings.Repeat("x", 43))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.CloseIdleConnections)
	return &Uploads{Core: core, Authority: core, Originals: originals, Journal: journal}, input, data, journal, httpFixture, originals
}
func TestUploadMultipleChunksThroughPublicSDKAndSingleLivePermit(t *testing.T) {
	u, in, data, j, server, _ := uploadsFixture(t)
	ctx := context.Background()
	record, permit, err := u.Prepare(ctx, "browser-token", in)
	if err != nil || permit == nil {
		t.Fatal(record, err)
	}
	if _, err := json.Marshal(permit); err == nil {
		t.Fatal("serialized permit")
	}
	copy := *permit
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			r, e := u.UploadNew(ctx, "browser-token", &copy)
			if e != nil || r.Phase != "completed" {
				t.Error(r, e)
			}
		})
	}
	wg.Wait()
	if server.begins != 1 || server.appends != 3 || server.finishes != 1 || !bytes.Equal(server.data, data) {
		t.Fatal("upload replay or truncation", server.begins, server.appends, server.finishes)
	}
	record, err = u.UploadNew(ctx, "browser-token", permit)
	if err != nil {
		t.Fatal(err)
	}
	record.Resource.Name = "tampered" // returned DTOs cannot modify the journal.
	saved, err := j.Read(ctx, in.Key())
	if err != nil || !matchesResource(in, *saved.Resource) {
		t.Fatal(saved, err)
	}
	_, again, err := u.Prepare(ctx, "browser-token", in)
	if err != nil || again != nil {
		t.Fatal("old upload became executable", err)
	}
}
func TestLostAppendSamePermitCanObserveThenContinueButOldRecordCannot(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprint(live), func(t *testing.T) {
			u, in, _, _, server, _ := uploadsFixture(t)
			ctx := context.Background()
			_, permit, err := u.Prepare(ctx, "browser-token", in)
			if err != nil {
				t.Fatal(err)
			}
			server.loseAppend = true
			if _, err := u.UploadNew(ctx, "browser-token", permit); err == nil {
				t.Fatal("lost append ack accepted")
			}
			if live {
				r, err := u.UploadNew(ctx, "browser-token", permit)
				if err != nil || r.Phase != "completed" {
					t.Fatal(r, err)
				}
				if server.appends != 3 || server.begins != 1 {
					t.Fatal("same chunk resent")
				}
			} else {
				for range 3 {
					if _, err := u.Observe(ctx, "browser-token", in); err == nil {
						t.Fatal("partial old record accepted")
					}
				}
				_, again, err := u.Prepare(ctx, "browser-token", in)
				if err != nil || again != nil {
					t.Fatal(err)
				}
				if server.appends != 1 || server.begins != 1 || server.finishes != 0 {
					t.Fatal("old record replayed")
				}
			}
		})
	}
}
func TestLostBeginNeverReissuedAndLostFinishOnlyObserved(t *testing.T) {
	for _, phase := range []string{"begin", "finish"} {
		t.Run(phase, func(t *testing.T) {
			u, in, _, _, server, _ := uploadsFixture(t)
			ctx := context.Background()
			_, permit, err := u.Prepare(ctx, "browser-token", in)
			if err != nil {
				t.Fatal(err)
			}
			server.loseBegin = phase == "begin"
			server.loseFinish = phase == "finish"
			if _, err := u.UploadNew(ctx, "browser-token", permit); err == nil {
				t.Fatal("ack loss accepted")
			}
			record, err := u.Observe(ctx, "browser-token", in)
			if phase == "finish" && (err != nil || record.Phase != "completed") {
				t.Fatal(record, err)
			}
			if phase == "begin" && err == nil {
				t.Fatal("unknown begin acquired new upload")
			}
			if server.begins != 1 || (phase == "finish" && server.finishes != 1) {
				t.Fatal("replayed external work")
			}
		})
	}
}
func TestUnknownJournalCommitsNeverMintOrSendNewBegin(t *testing.T) {
	for _, phase := range []string{"admit", "beginning"} {
		t.Run(phase, func(t *testing.T) {
			u, in, _, j, server, _ := uploadsFixture(t)
			ctx := context.Background()
			j.loseAdmit = phase == "admit"
			j.losePhase = phase
			_, permit, err := u.Prepare(ctx, "browser-token", in)
			if phase == "admit" {
				if err == nil || permit != nil {
					t.Fatal("unknown admit minted permit")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := u.UploadNew(ctx, "browser-token", permit); err == nil {
					t.Fatal("unknown fence accepted")
				}
			}
			if _, err := u.Observe(ctx, "browser-token", in); err == nil {
				t.Fatal("unknown row accepted")
			}
			_, again, err := u.Prepare(ctx, "browser-token", in)
			if err != nil || again != nil {
				t.Fatal(err)
			}
			if server.begins != 0 || server.appends != 0 {
				t.Fatal("unknown commit started IO")
			}
		})
	}
}
func TestUploadLateRevokeKeepsPrivateReceiptButReturnsNoResource(t *testing.T) {
	for _, phase := range []string{"begin", "append", "finish"} {
		t.Run(phase, func(t *testing.T) {
			u, in, _, j, server, _ := uploadsFixture(t)
			ctx := context.Background()
			_, permit, err := u.Prepare(ctx, "browser-token", in)
			if err != nil {
				t.Fatal(err)
			}
			server.revokeAt = phase
			got, err := u.UploadNew(ctx, "browser-token", permit)
			if err == nil || got.Resource != nil {
				t.Fatal("revoked caller received result", got, err)
			}
			saved, err := j.Read(ctx, in.Key())
			if err != nil || saved.UploadID != "upload" {
				t.Fatal("observed receipt discarded", saved, err)
			}
			if phase == "finish" && (saved.Resource == nil || !matchesResource(in, *saved.Resource)) {
				t.Fatal("confirmed private result discarded")
			}
			if got, err := u.Observe(ctx, "browser-token", in); err == nil || got.Resource != nil {
				t.Fatal("revoked observer received resource")
			}
		})
	}
}
func TestOriginalMutationOrRemovedCurrentLinkDoesNotFinish(t *testing.T) {
	for _, kind := range []string{"link", "bytes", "receipt"} {
		t.Run(kind, func(t *testing.T) {
			u, in, _, _, server, originals := uploadsFixture(t)
			ctx := context.Background()
			_, permit, err := u.Prepare(ctx, "browser-token", in)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "link":
				originals.deny = true
			case "receipt":
				server.wrongResource = true
			case "bytes":
				server.mutate = func() {
					f, e := os.OpenFile(originals.path, os.O_WRONLY, 0)
					if e != nil {
						panic(e)
					}
					f.WriteAt([]byte{99}, 0)
					f.Close()
				}
			}
			if got, err := u.UploadNew(ctx, "browser-token", permit); err == nil || got.Phase == "completed" {
				t.Fatal("changed original accepted", got, err)
			}
			if kind != "receipt" && server.finishes != 0 {
				t.Fatal("changed original published")
			}
		})
	}
}
func TestUploadSetScopeAndCurrentCoreLimit(t *testing.T) {
	_, in, _, _, _, _ := uploadsFixture(t)
	inputs := make([]UploadInput, 30)
	for i := range inputs {
		inputs[i] = in
		inputs[i].AssetID = fmt.Sprint("asset", i)
	}
	if err := ValidateUploadSet(inputs); err != nil {
		t.Fatal(err)
	}
	inputs = append(inputs, in)
	if ValidateUploadSet(inputs) == nil {
		t.Fatal("silently exceeded public Core limit")
	}
	in.Bytes = MaxOriginalBytes + 1
	if ValidateUploadSet([]UploadInput{in}) == nil {
		t.Fatal("oversize original accepted")
	}
}

func TestNewProjectOrBrowserScopeUsesIndependentAttemptAndReadonlyContentReuse(t *testing.T) {
	u, in, _, j, server, originals := uploadsFixture(t)
	ctx := context.Background()
	_, first, err := u.Prepare(ctx, "browser-token", in)
	if err != nil {
		t.Fatal(err)
	}
	completed, err := u.UploadNew(ctx, "browser-token", first)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"browser", "project"} {
		t.Run(kind, func(t *testing.T) {
			next := in
			token := "browser-token"
			if kind == "browser" {
				next.Authorization.SessionID = "replacement-session"
				token = "replacement-token"
			} else {
				next.Project = "linked-project"
				originals.fact.Project = next.Project
			}
			if next.Key() == in.Key() {
				t.Fatal("attempt scope aliased content identity")
			}
			if got, err := u.UploadNew(ctx, token, first); kind == "browser" && (err == nil || got.Resource != nil) {
				t.Fatal("new browser borrowed old permit")
			}
			_, permit, err := u.Prepare(ctx, token, next)
			if err != nil || permit == nil {
				t.Fatal("fresh scope unable to admit", err)
			}
			record, err := u.UploadNew(ctx, token, permit)
			if err != nil || record.Resource == nil || *record.Resource != *completed.Resource {
				t.Fatal("fresh scoped receipt reuse failed", record, err)
			}
			if server.begins != 1 || server.appends != 3 || server.finishes != 1 {
				t.Fatal("confirmed content uploaded again")
			}
			old, err := j.Read(ctx, in.Key())
			if err != nil || old.Input != in {
				t.Fatal("new scope changed old attempt", err)
			}
			originals.fact.Project = in.Project
		})
	}
}

func TestUnknownUploadDoesNotLendItsPermitOrUploadIDToNewScope(t *testing.T) {
	u, in, _, j, server, _ := uploadsFixture(t)
	ctx := context.Background()
	_, old, err := u.Prepare(ctx, "browser-token", in)
	if err != nil {
		t.Fatal(err)
	}
	server.loseAppend = true
	if _, err := u.UploadNew(ctx, "browser-token", old); err == nil {
		t.Fatal("lost ack accepted")
	}
	next := in
	next.Authorization.SessionID = "replacement-session"
	if got, err := u.UploadNew(ctx, "replacement-token", old); err == nil || got.Resource != nil {
		t.Fatal("unknown old permit accepted new browser")
	}
	record, permit, err := u.Prepare(ctx, "replacement-token", next)
	if err != nil || permit == nil || record.Phase != "prepared" || record.UploadID != "" || record.Offset != 0 {
		t.Fatal("new scope inherited unknown IO", record, err)
	}
	oldRecord, err := j.Read(ctx, in.Key())
	if err != nil || oldRecord.Phase != "appending" || oldRecord.PendingEnd != UploadChunkBytes {
		t.Fatal("old unknown evidence changed", oldRecord, err)
	}
	if server.begins != 1 || server.appends != 1 {
		t.Fatal("preparation replayed old work")
	}
}

func TestJournalValidationNeverTreatsUnknownOrScopeChangesAsKnownTransitions(t *testing.T) {
	_, in, _, _, _, _ := uploadsFixture(t)
	before := UploadRecord{Input: in, Phase: "prepared"}
	if ValidateUploadRecord(before) != nil {
		t.Fatal("prepared fact invalid")
	}
	after := before
	after.Sequence = 1
	after.Phase = "beginning"
	if ValidateUploadTransition(before, after) != nil {
		t.Fatal("begin fence invalid")
	}
	for _, change := range []func(*UploadRecord){func(r *UploadRecord) { r.Input.Project = "other" }, func(r *UploadRecord) { r.Sequence = 4 }, func(r *UploadRecord) { r.Phase = "unknown-v2" }, func(r *UploadRecord) { r.Phase = "uploading"; r.UploadID = "unowned" }} {
		invalid := after
		change(&invalid)
		if ValidateUploadTransition(before, invalid) == nil {
			t.Fatal("unknown transition accepted", invalid)
		}
	}
	phase := UploadRecord{Input: in, Sequence: 2, Phase: "appending", UploadID: "upload", Offset: 0, PendingEnd: UploadChunkBytes}
	after = phase
	after.Sequence++
	after.Phase = "uploading"
	after.PendingEnd = 0
	after.Offset = UploadChunkBytes
	if ValidateUploadTransition(phase, after) != nil {
		t.Fatal("confirmed append status invalid")
	}
	after.Offset = 1
	if ValidateUploadTransition(phase, after) == nil {
		t.Fatal("partial unconfirmed append released fence")
	}
}

func TestCompletedUploadDoesNotReturnCachedResourceAfterCurrentLinkIsRemoved(t *testing.T) {
	u, in, _, j, _, originals := uploadsFixture(t)
	ctx := context.Background()
	_, permit, err := u.Prepare(ctx, "browser-token", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.UploadNew(ctx, "browser-token", permit); err != nil {
		t.Fatal(err)
	}
	originals.deny = true
	if result, err := u.Observe(ctx, "browser-token", in); err == nil || result.Resource != nil {
		t.Fatal("revoked current link exposed cached resource", result, err)
	}
	if result, err := u.UploadNew(ctx, "browser-token", permit); err == nil || result.Resource != nil {
		t.Fatal("live permit bypassed removed current link", result, err)
	}
	saved, err := j.Read(ctx, in.Key())
	if err != nil || saved.Phase != "completed" || saved.Resource == nil {
		t.Fatal("private confirmed receipt was lost", saved, err)
	}
}
