package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type resultFixture struct {
	materializer generationresult.Materializer
	repo         *GenerationResultFileStore
	files        *assets.Store
	db           *sql.DB
	request      generationresult.Request
	data         []byte
	calls        *atomic.Int64
	originals    *resultOriginals
	truncated    *atomic.Bool
}
type resultOriginals struct {
	generationresult.AssetOriginals
	calls atomic.Int64
	after func()
	last  assets.Asset
}

func (o *resultOriginals) Prepare(ctx context.Context, r generationresult.Request, f *os.File) (generationresult.OriginalLease, error) {
	o.calls.Add(1)
	lease, err := o.AssetOriginals.Prepare(ctx, r, f)
	if lease != nil {
		o.last = lease.Record()
	}
	if o.after != nil {
		o.after()
	}
	return lease, err
}
func resultFixtureNew(t *testing.T) resultFixture {
	t.Helper()
	ctx := context.Background()
	projects, files, db := fixtureAssets(t)
	p, err := projects.Create(ctx, "owner", "result-project", project.CreateInput{Title: "生成原件", Kind: "canvas"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	picture := image.NewNRGBA(image.Rect(0, 0, 640, 640))
	rand.New(rand.NewSource(71)).Read(picture.Pix)
	var data bytes.Buffer
	if err = png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	if data.Len() <= 1<<20 {
		t.Fatal("fixture must exercise multiple public chunks")
	}
	sum := sha256.Sum256(data.Bytes())
	resource := protocol.Resource{ID: "core-result", Name: "provider-image.png", MIMEType: "image/png", ByteSize: int64(data.Len()), ApplicationID: generationresult.ApplicationID, SHA256: hex.EncodeToString(sum[:])}
	raw, _ := json.Marshal(map[string]any{"resources": []protocol.Resource{resource}, "seed": json.Number("9007199254740993")})
	outcome := &protocol.TaskOutcome{Status: "completed", Result: raw, RecordedAt: 1}
	body, _ := json.Marshal(outcome)
	sum = sha256.Sum256(body)
	request := generationresult.Request{Owner: "owner", Project: p.ID, TaskID: "visual-task", CoreTaskID: "core-task", OutcomeSHA256: hex.EncodeToString(sum[:]), Resource: resource, Filename: "model-visual-ta.png", Kind: "image", Outcome: outcome}
	calls := &atomic.Int64{}
	truncated := &atomic.Bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct {
			Session, Method string
			Params          struct {
				ID     string
				Offset int64
				Limit  int
			}
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Session != "exact-original-actor" || in.Method != "resource.chunk" || in.Params.ID != resource.ID || r.URL.Path != "/v1/applications/"+generationresult.ApplicationID+"/rpc" {
			w.WriteHeader(403)
			return
		}
		end := min(in.Params.Offset+(1<<20), resource.ByteSize)
		part := data.Bytes()[in.Params.Offset:end]
		if truncated.Load() {
			part = part[:len(part)/2]
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(client.ResourceChunk{Resource: resource, Offset: in.Params.Offset, NextOffset: end, EOF: end == resource.ByteSize, Data: base64.StdEncoding.EncodeToString(part)})
	}))
	t.Cleanup(server.Close)
	sdk, err := client.New(server.URL, generationresult.ApplicationID, strings.Repeat("s", 43))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sdk.CloseIdleConnections)
	repo, err := NewGenerationResultFiles(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	originals := &resultOriginals{AssetOriginals: generationresult.AssetOriginals{Store: files}}
	return resultFixture{generationresult.Materializer{Repository: repo, Originals: originals, Core: sdk, StagingRoot: root}, repo, files, db, request, data.Bytes(), calls, originals, truncated}
}
func resultFresh(context.Context) error { return nil }
func resultCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGenerationResultPublicChunksActualOriginalAtomicReceiptAndReadOnlyReplay(t *testing.T) {
	f := resultFixtureNew(t)
	ctx := context.Background()
	out, err := f.materializer.Materialize(ctx, "exact-original-actor", f.request, resultFresh)
	if err != nil {
		t.Fatal(err)
	}
	if out.Asset.ID == "" || out.ReceiptID != f.request.ReceiptID() || f.calls.Load() != 2 || f.originals.calls.Load() != 1 {
		t.Fatal("publication evidence", err, f.calls.Load())
	}
	file, a, err := f.files.Content(ctx, "owner", out.Asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	original, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(original, f.data) || a != out.Asset {
		t.Fatal("full original mismatch", err)
	}
	again, err := f.materializer.Materialize(ctx, "exact-original-actor", f.request, resultFresh)
	if err != nil || again != out || f.calls.Load() != 2 || f.originals.calls.Load() != 1 {
		t.Fatal("replay redownloaded or restaged", err)
	}
	if resultCount(t, f.db, "visual_assets") != 1 || resultCount(t, f.db, "asset_upload_receipts") != 1 {
		t.Fatal("result rows split")
	}
	if _, err = json.Marshal(out); err == nil {
		t.Fatal("private custody serialized")
	}
	record, err := f.repo.Lookup(ctx, f.request)
	if err != nil || record.State != "published" || record.Asset == nil || *record.Asset != a {
		t.Fatal("private receipt lost custody", err)
	}
}

type resultUncertainRepository struct {
	generationresult.Repository
	phase string
}

func (r resultUncertainRepository) Staged(ctx context.Context, q generationresult.Request, a assets.Asset) error {
	err := r.Repository.Staged(ctx, q, a)
	if err == nil && r.phase == "stage" {
		return &sqlite.CommitError{Cause: errors.New("lost stage acknowledgement")}
	}
	return err
}
func (r resultUncertainRepository) Publish(ctx context.Context, q generationresult.Request, a assets.Asset) (generationresult.Published, error) {
	out, err := r.Repository.Publish(ctx, q, a)
	if err == nil && r.phase == "publish" {
		return out, &sqlite.CommitError{Cause: errors.New("lost publish acknowledgement")}
	}
	return out, err
}
func TestGenerationResultUnknownAcknowledgementRetainsBytesAndDoesNotRestage(t *testing.T) {
	for _, phase := range []string{"stage", "publish"} {
		t.Run(phase, func(t *testing.T) {
			f := resultFixtureNew(t)
			ctx := context.Background()
			m := f.materializer
			m.Repository = resultUncertainRepository{f.repo, phase}
			if _, err := m.Materialize(ctx, "exact-original-actor", f.request, resultFresh); err == nil {
				t.Fatal("lost ack hidden")
			}
			record, err := f.repo.Lookup(ctx, f.request)
			if err != nil || record.Asset == nil {
				t.Fatal("original evidence lost", err)
			}
			f.materializer = resultReopen(t, f)
			again, err := f.materializer.Materialize(ctx, "exact-original-actor", f.request, resultFresh)
			if phase == "stage" {
				if err == nil || again.Asset.ID != "" || record.State != "staged" {
					t.Fatal("old stage acquired new publication", err)
				}
			} else if err != nil || again.Asset.ID != record.Asset.ID {
				t.Fatal("known receipt not delivered", err)
			}
			if f.calls.Load() != 2 || f.originals.calls.Load() != 1 {
				t.Fatal("unknown repeated physical I/O")
			}
		})
	}
}

func TestGenerationResultLateRevocationCannotPublishAndOldIntentDoesNotRestart(t *testing.T) {
	f := resultFixtureNew(t)
	var revoked atomic.Bool
	f.originals.after = func() { revoked.Store(true) }
	fresh := func(context.Context) error {
		if revoked.Load() {
			return errors.New("original actor revoked")
		}
		return nil
	}
	if _, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, fresh); err == nil {
		t.Fatal("late revoked publication succeeded")
	}
	if resultCount(t, f.db, "visual_assets") != 0 {
		t.Fatal("late revoked original became visible")
	}
	revoked.Store(false)
	if _, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, fresh); err == nil {
		t.Fatal("old writing intent minted new writer")
	}
	if f.calls.Load() != 2 || f.originals.calls.Load() != 1 {
		t.Fatal("revoked attempt restarted")
	}
}

func TestGenerationResultSQLIgnoreAndRewriteCannotAcknowledgePublication(t *testing.T) {
	for _, scenario := range []string{"claim-ignore", "claim-rewrite", "asset-ignore", "asset-rewrite"} {
		t.Run(scenario, func(t *testing.T) {
			f := resultFixtureNew(t)
			statements := map[string]string{
				"claim-ignore":  `CREATE TRIGGER break_result BEFORE INSERT ON asset_upload_receipts BEGIN SELECT RAISE(IGNORE); END`,
				"claim-rewrite": `CREATE TRIGGER break_result AFTER INSERT ON asset_upload_receipts BEGIN UPDATE asset_upload_receipts SET fingerprint='wrong' WHERE id=NEW.id; END`,
				"asset-ignore":  `CREATE TRIGGER break_result BEFORE INSERT ON visual_assets BEGIN SELECT RAISE(IGNORE); END`,
				"asset-rewrite": `CREATE TRIGGER break_result AFTER INSERT ON visual_assets BEGIN UPDATE visual_assets SET storage_key='changed' WHERE id=NEW.id; END`,
			}
			if _, err := f.db.Exec(statements[scenario]); err != nil {
				t.Fatal(err)
			}
			if _, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh); err == nil {
				t.Fatal("trigger produced false acknowledgement")
			}
			if resultCount(t, f.db, "visual_assets") != 0 {
				t.Fatal("failed publication left asset")
			}
			if strings.HasPrefix(scenario, "claim") && f.calls.Load() != 0 {
				t.Fatal("claim failure issued I/O")
			}
		})
	}
}

func TestGenerationResultConcurrentClaimHasOnePhysicalWriter(t *testing.T) {
	f := resultFixtureNew(t)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh)
			if err == nil {
				ids <- out.Asset.ID
			}
		}()
	}
	wg.Wait()
	close(ids)
	var first string
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("concurrent different originals")
		}
	}
	if first == "" || f.calls.Load() != 2 || f.originals.calls.Load() != 1 || resultCount(t, f.db, "visual_assets") != 1 {
		t.Fatal("no single physical writer", f.calls.Load(), f.originals.calls.Load())
	}
}

func TestGenerationResultTruncatedPublicHTTPResourceNeverStages(t *testing.T) {
	f := resultFixtureNew(t)
	f.truncated.Store(true)
	if _, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh); err == nil {
		t.Fatal("truncated response accepted")
	}
	if f.originals.calls.Load() != 0 || resultCount(t, f.db, "visual_assets") != 0 {
		t.Fatal("partial result published")
	}
	calls := f.calls.Load()
	f.truncated.Store(false)
	if _, err := f.materializer.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh); err == nil {
		t.Fatal("old interrupted claim redownloaded")
	}
	if f.calls.Load() != calls {
		t.Fatal("unknown download retried from stored intent")
	}
}

func TestGenerationResultExistingBindingCannotSwitchCoreTaskProjectOrOwner(t *testing.T) {
	f := resultFixtureNew(t)
	ctx := context.Background()
	if _, err := f.materializer.Materialize(ctx, "exact-original-actor", f.request, resultFresh); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*generationresult.Request){func(r *generationresult.Request) { r.CoreTaskID = "other-core" }, func(r *generationresult.Request) { r.Project = "other-project" }, func(r *generationresult.Request) { r.Owner = "other-owner" }} {
		r := f.request
		change(&r)
		if _, err := f.materializer.Materialize(ctx, "exact-original-actor", r, resultFresh); err == nil {
			t.Fatal("foreign or changed binding published")
		}
	}
	if f.calls.Load() != 2 || f.originals.calls.Load() != 1 || resultCount(t, f.db, "visual_assets") != 1 {
		t.Fatal("changed binding restarted I/O")
	}
}

func resultReopen(t *testing.T, f resultFixture) generationresult.Materializer {
	t.Helper()
	var sequence int
	var name, path string
	if err := f.db.QueryRow(`PRAGMA database_list`).Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(context.Background(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	files, err := assets.New(context.Background(), db, filepath.Dir(path), assets.PolicyDeclaration{Service: "visual", Policy: project.ReferencePolicy{}})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewGenerationResultFiles(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	m := f.materializer
	m.Repository = repo
	m.Originals = generationresult.AssetOriginals{Store: files}
	return m
}

func (r resultUncertainRepository) Claim(ctx context.Context, q generationresult.Request) (generationresult.Record, bool, error) {
	record, created, err := r.Repository.Claim(ctx, q)
	if err == nil && created && r.phase == "claim" {
		return generationresult.Record{}, false, &sqlite.CommitError{Cause: errors.New("claim acknowledgement lost")}
	}
	return record, created, err
}
func TestGenerationResultUnknownClaimNeverMintsAWriterAcrossReopen(t *testing.T) {
	f := resultFixtureNew(t)
	m := f.materializer
	m.Repository = resultUncertainRepository{f.repo, "claim"}
	if _, err := m.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh); err == nil {
		t.Fatal("unknown claim acknowledged")
	}
	if f.calls.Load() != 0 || f.originals.calls.Load() != 0 {
		t.Fatal("unknown claim issued I/O")
	}
	record, err := f.repo.Lookup(context.Background(), f.request)
	if err != nil || record == nil || record.State != "writing" || record.Asset != nil {
		t.Fatal("unknown claim fact missing", err)
	}
	m = resultReopen(t, f)
	if _, err = m.Materialize(context.Background(), "exact-original-actor", f.request, resultFresh); err == nil || f.calls.Load() != 0 {
		t.Fatal("restored claim minted writer", err)
	}
}
