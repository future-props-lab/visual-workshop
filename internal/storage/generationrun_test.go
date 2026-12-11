package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

// Only the external Core ports are synthetic here. Assets originals, scoped
// links, upload journal, business rows, retention and dispatch use real SQLite.
type intakeExternal struct {
	apphost.Authority
	begins, appends, catalog int
	name, mime               string
	size                     int64
	data                     []byte
	resource                 *protocol.Resource
	failBegin                bool
	afterFinish              func()
}

func (*intakeExternal) ApplicationID() string { return coregeneration.ApplicationID }
func (*intakeExternal) Introspect(ctx context.Context, token string) (client.Session, error) {
	if token != "original-token" {
		return client.Session{}, errors.New("wrong token")
	}
	return client.Session{ID: "original-session", Kind: "browser", Audience: coregeneration.ApplicationID, Expires: time.Now().Add(time.Hour).Unix(), Account: protocol.Account{ID: "owner", Role: "user", Active: true}}, ctx.Err()
}
func (e *intakeExternal) GenerationModel(ctx context.Context, _ string, q protocol.GenerationModelRequest) (protocol.GenerationModel, error) {
	e.catalog++
	return protocol.GenerationModel{ModelID: q.ModelID, ProviderID: "provider", ProviderKind: "volcengine_image", ProviderName: "Provider", ModelSlug: "model", ReferenceRules: protocol.GenerationReferenceRules{FrameConstraints: true}}, ctx.Err()
}
func (e *intakeExternal) BeginUpload(ctx context.Context, _ string, name, mime string, size int64) (protocol.UploadProgress, error) {
	e.begins++
	if e.failBegin {
		e.failBegin = false
		return protocol.UploadProgress{}, errors.New("confirmation lost")
	}
	e.name, e.mime, e.size = name, mime, size
	e.data = nil
	return protocol.UploadProgress{ID: "owned-upload"}, ctx.Err()
}
func (e *intakeExternal) AppendUpload(ctx context.Context, _, id string, offset int64, b []byte) (protocol.UploadProgress, error) {
	e.appends++
	if offset != int64(len(e.data)) {
		return protocol.UploadProgress{}, errors.New("offset changed")
	}
	e.data = append(e.data, b...)
	return protocol.UploadProgress{ID: id, Offset: int64(len(e.data))}, ctx.Err()
}
func (e *intakeExternal) UploadStatus(ctx context.Context, _, id string) (protocol.UploadProgress, error) {
	return protocol.UploadProgress{ID: id, Offset: int64(len(e.data)), Completed: e.resource != nil}, ctx.Err()
}
func (e *intakeExternal) FinishUpload(ctx context.Context, _, _ string) (protocol.Resource, error) {
	sum := sha256.Sum256(e.data)
	r := protocol.Resource{ID: "confirmed-resource", ApplicationID: coregeneration.ApplicationID, Name: e.name, MIMEType: e.mime, ByteSize: int64(len(e.data)), SHA256: hex.EncodeToString(sum[:])}
	e.resource = &r
	if e.afterFinish != nil {
		e.afterFinish()
	}
	return r, ctx.Err()
}
func (e *intakeExternal) FindResource(ctx context.Context, _, name, mime, sha string, size int64) (*protocol.Resource, error) {
	r := e.resource
	if r != nil && r.Name == name && r.MIMEType == mime && r.SHA256 == sha && r.ByteSize == size {
		copy := *r
		return &copy, ctx.Err()
	}
	return nil, ctx.Err()
}

func generationUseCase(t *testing.T) (*generationrun.Intake, *Projects, *intakeExternal, coregeneration.UploadInput, func(string) error) {
	t.Helper()
	projects, _, assetsDB, originals, in, _ := generationOriginalFixture(t)
	repo, err := NewGenerationIntakes(context.Background(), projects)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := NewGenerationUploadJournal(context.Background(), projects.db)
	if err != nil {
		t.Fatal(err)
	}
	external := &intakeExternal{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: external, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	uploads := &coregeneration.Uploads{Core: external, Authority: external, Jobs: host.BackgroundJobs(), Originals: originals, Journal: journal}
	service := &generationrun.Intake{Store: repo, Catalog: external, Originals: originals, Uploads: uploads, Jobs: host.BackgroundJobs()}
	mutate := func(q string) error { _, err := assetsDB.Exec(q, in.AssetID); return err }
	return service, projects, external, in, mutate
}
func generationSubject(t *testing.T) generationrun.Subject {
	return generationrun.Subject{Owner: "owner", Token: "original-token", Actor: intakeActor(t, "original-session")}
}
func generationRunRequest(in coregeneration.UploadInput) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"kind": "image", "model_id": "model", "prompt": "Synthetic generation", "seed": json.Number("9007199254740993"), "reference_asset_id": in.AssetID})
	return raw
}

func TestGenerationUseCaseUploadsOnceThenAtomicallyAdmitsNineAndReplaysReadOnly(t *testing.T) {
	service, projects, external, in, mutate := generationUseCase(t)
	ctx := context.Background()
	subject := generationSubject(t)
	raw := generationRunRequest(in)
	batch := &generation.Batch{GridSize: 9, GridOutput: "nodes"}
	out, err := service.Create(ctx, subject, "request", in.Project, raw, batch)
	if err != nil || len(out.Records) != 9 || len(out.Permits) != 9 || len(out.Result) == 0 {
		t.Fatal("batch not admitted", len(out.Records), err)
	}
	if external.begins != 1 || external.appends != 1 || external.catalog != 1 {
		t.Fatal("references prepared per child instead of once", external)
	}
	if countIntake(t, projects, "visual_generation_tasks") != 9 || countIntake(t, projects, "dispatch") != 9 || countIntake(t, projects, "visual_generation_batches") != 1 {
		t.Fatal("partial business admission")
	}
	if err := mutate(`DELETE FROM asset_visual_project_links WHERE asset_id=?`); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, err := service.Create(ctx, subject, "request", in.Project, raw, batch)
		if err != nil || len(again.Permits) != 0 || len(again.Records) != 9 || string(again.Result) != string(out.Result) {
			t.Fatal("known replay not read-only", err)
		}
	}
	if external.begins != 1 || external.catalog != 1 {
		t.Fatal("replay re-prepared original")
	}
	changed := json.RawMessage(strings.Replace(string(raw), "Synthetic generation", "other input", 1))
	if _, err := service.Create(ctx, subject, "request", in.Project, changed, batch); err == nil {
		t.Fatal("same request accepted changed input")
	}
}

func TestGenerationUseCaseDoesNotAdmitNewVersionAfterUpload(t *testing.T) {
	service, projects, external, in, mutate := generationUseCase(t)
	external.afterFinish = func() {
		if err := mutate(`UPDATE visual_assets SET revision=revision+1 WHERE id=?`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Create(context.Background(), generationSubject(t), "request", in.Project, generationRunRequest(in), nil); err == nil {
		t.Fatal("new version adopted after upload")
	}
	if countIntake(t, projects, "visual_generation_tasks") != 0 || countIntake(t, projects, "dispatch") != 0 {
		t.Fatal("changed original admitted tasks")
	}
	stored, err := service.Store.Get(context.Background(), "owner", "request")
	if err != nil || stored.State != "aborted" {
		t.Fatal("failed preparation not retained", stored.State, err)
	}
	if countIntake(t, projects, "visual_native_generation_uploads") != 1 {
		t.Fatal("confirmed upload receipt discarded")
	}
}

func TestGenerationUseCaseRetainsUnknownUploadAndOnlyNewRequestPreparesAgain(t *testing.T) {
	service, projects, external, in, _ := generationUseCase(t)
	external.failBegin = true
	ctx := context.Background()
	subject := generationSubject(t)
	raw := generationRunRequest(in)
	if _, err := service.Create(ctx, subject, "unknown-request", in.Project, raw, nil); err == nil {
		t.Fatal("uncertain Begin accepted")
	}
	if _, err := service.Create(ctx, subject, "unknown-request", in.Project, raw, nil); err == nil {
		t.Fatal("old uncertain request resumed")
	}
	if external.begins != 1 {
		t.Fatal("old uncertain Begin replayed")
	}
	out, err := service.Create(ctx, subject, "explicit-new-request", in.Project, raw, nil)
	if err != nil || len(out.Permits) != 1 || external.begins != 2 {
		t.Fatal("explicit new preparation blocked or reused old attempt", err)
	}
	if countIntake(t, projects, "visual_native_generation_uploads") != 2 {
		t.Fatal("old uncertain upload overwritten")
	}
}
