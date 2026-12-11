package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/google/uuid"
)

func segmentFixture(t *testing.T, fresh func(context.Context) error) (*SegmentHandoffs, apphost.ConnectedAccount, protocol.SegmentHandoff, protocol.SegmentManifest, *os.File) {
	t.Helper()
	s, files, _ := fixtureAssets(t)
	p := createCanvasProject(t, s)
	scopeJSON, _ := json.Marshal(project.SegmentConnectionScope{Purpose: "video.segment-handoff", Projects: []string{p.ID}, AllowNew: true})
	a := apphost.ConnectedAccount{ID: uuid.NewString(), OwnerID: "owner", SourceApplication: "dsh-video-editor", SourceAccount: "different-video-account", Scope: scopeJSON, Refresh: fresh}
	zero := int64(0)
	target := protocol.SegmentTarget{Project: p.ID, Expected: &zero}
	body := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0, 'i', 's', 'o', 'm', 'm', 'p', '4', '2'}
	h := sha256.Sum256(body)
	path := filepath.Join(t.TempDir(), "original.mp4")
	if e := os.WriteFile(path, body, 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.Close() })
	m := protocol.SegmentManifest{Target: &target, Files: []protocol.SegmentDescription{{Filename: "original.mp4", MIME: "video/mp4", Bytes: int64(len(body)), SHA: hex.EncodeToString(h[:])}}, Labels: []string{"copied segment"}}
	digest, e := m.Digest()
	if e != nil {
		t.Fatal(e)
	}
	scope := protocol.SegmentHandoff{SourceProject: "source-video-project", Task: uuid.NewString(), ManifestSHA: digest, Target: target}
	return &SegmentHandoffs{Projects: s, Files: files}, a, scope, m, f
}
func stagePrepare(t *testing.T, s *SegmentHandoffs, a apphost.ConnectedAccount, scope protocol.SegmentHandoff, m protocol.SegmentManifest, file *os.File) {
	t.Helper()
	batch, e := s.Stage(context.Background(), a, scope, m, 0, file)
	if e != nil || batch.State != "sealed" {
		t.Fatal(batch, e)
	}
	status, e := s.Status(context.Background(), a, scope)
	if e != nil || status.State != "staging" || status.FilesState != "sealed" || len(status.AssetIDs) != 1 {
		t.Fatal("lost stage cannot be read", status, e)
	}
	out, e := s.Prepare(context.Background(), a, scope)
	if e != nil || out.State != "prepared" {
		t.Fatal(out, e)
	}
}
func TestSegmentHandoffExistingAndNewCanvasCommitWholeGroupOnlyOnce(t *testing.T) {
	for _, newProject := range []bool{false, true} {
		t.Run(map[bool]string{false: "existing", true: "new"}[newProject], func(t *testing.T) {
			s, a, scope, m, f := segmentFixture(t, projectFresh)
			if newProject {
				title := "Explicit new target"
				scope.Target = protocol.SegmentTarget{Project: uuid.NewString(), NewTitle: &title}
				m.Target = &scope.Target
				scope.ManifestSHA, _ = m.Digest()
			}
			ctx := context.Background()
			before, _ := s.Projects.List(ctx, a.OwnerID)
			stagePrepare(t, s, a, scope, m, f)
			during, _ := s.Projects.List(ctx, a.OwnerID)
			if len(during) != len(before) {
				t.Fatal("fake project created before commit")
			}
			if !newProject {
				c, _ := s.Projects.Canvas(ctx, a.OwnerID, scope.Target.Project)
				if c.Revision != 0 || string(c.Nodes) != "[]" {
					t.Fatal("prepare wrote canvas")
				}
				if _, e := s.Projects.PutCanvas(ctx, a.OwnerID, scope.Target.Project, textCanvasInput(t, 0, "must be fenced"), projectFresh); e == nil {
					t.Fatal("prepared target was not fenced")
				}
			}
			out, e := s.Commit(ctx, a, scope)
			if e != nil || out.State != "published" || len(out.Nodes) != 1 || len(out.AssetIDs) != 1 {
				t.Fatal(out, e)
			}
			canvas, e := s.Projects.Canvas(ctx, a.OwnerID, scope.Target.Project)
			if e != nil || canvas.Revision != 1 {
				t.Fatal(canvas, e)
			}
			var nodes []map[string]any
			json.Unmarshal(canvas.Nodes, &nodes)
			if len(nodes) != 1 || nodes[0]["id"] != out.Nodes[0] || nodes[0]["asset_id"] != out.AssetIDs[0] || nodes[0]["final_output_id"] == nil {
				t.Fatal(nodes, out)
			}
			again, e := s.Commit(ctx, a, scope)
			if e != nil || hashValue(again) != hashValue(out) {
				t.Fatal("duplicate commit changed receipt", again, e)
			}
			var count int
			s.Projects.db.QueryRow(`SELECT count(*) FROM visual_node_outputs WHERE project_id=?`, scope.Target.Project).Scan(&count)
			if count != 1 {
				t.Fatal("duplicate output", count)
			}
			if _, e = s.Abort(ctx, a, scope); e == nil {
				t.Fatal("published decision aborted")
			}
			status, e := s.Status(ctx, a, scope)
			if e != nil || hashValue(status) != hashValue(out) {
				t.Fatal(status, e)
			}
		})
	}
}

type lostSegmentPublication struct {
	SegmentOriginals
	lost bool
}

func (p *lostSegmentPublication) SettleVisualSegmentBatch(ctx context.Context, owner string, scope protocol.SegmentHandoff, publish bool, fresh func(context.Context) error) (assets.VisualSegmentBatch, error) {
	out, e := p.SegmentOriginals.SettleVisualSegmentBatch(ctx, owner, scope, publish, fresh)
	if e == nil && publish && p.lost {
		return assets.VisualSegmentBatch{}, errors.New("actual asset commit reply lost")
	}
	return out, e
}
func TestSegmentHandoffUnknownPublicationStatusNeverWritesCanvasAndReopenRetainsDecision(t *testing.T) {
	s, a, scope, m, f := segmentFixture(t, projectFresh)
	stagePrepare(t, s, a, scope, m, f)
	originals := s.Files
	s.Files = &lostSegmentPublication{SegmentOriginals: originals, lost: true}
	if _, e := s.Commit(context.Background(), a, scope); e == nil {
		t.Fatal("lost reply treated as success")
	}
	var seq int
	var name, path string
	if e := s.Projects.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); e != nil {
		t.Fatal(e)
	}
	root := filepath.Dir(filepath.Dir(path))
	s.Projects.db.Close()
	db, e := schema.Open(context.Background(), root, "visual")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	refs, e := retention.NewWithPolicy(db, originals.(*assets.Store), "visual_canvas_reference_mutations", "visual", project.ReferencePolicy{})
	if e != nil {
		t.Fatal(e)
	}
	reopened := &SegmentHandoffs{Projects: NewProjects(db, refs), Files: originals}
	for range 2 {
		status, e := reopened.Status(context.Background(), a, scope)
		if e != nil || status.State != "commit" || status.FilesState != "published" || len(status.AssetIDs) != 1 {
			t.Fatal(status, e)
		}
		canvas, e := reopened.Projects.Canvas(context.Background(), a.OwnerID, scope.Target.Project)
		if e != nil || canvas.Revision != 0 || string(canvas.Nodes) != "[]" {
			t.Fatal("status replayed unknown commit", canvas, e)
		}
	}
	out, e := reopened.Commit(context.Background(), a, scope)
	if e != nil || out.State != "published" {
		t.Fatal("explicit same decision could not settle", out, e)
	}
}
func TestSegmentHandoffRefusesStaleForeignRevokedAndLegacyUnknownWithoutChangingThem(t *testing.T) {
	for _, mode := range []string{"stale", "foreign", "wrong connection", "revoked", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			s, a, scope, m, f := segmentFixture(t, projectFresh)
			ctx := context.Background()
			if mode == "stale" {
				if _, e := s.Projects.PutCanvas(ctx, a.OwnerID, scope.Target.Project, textCanvasInput(t, 0, "saved draft"), projectFresh); e != nil {
					t.Fatal(e)
				}
				if _, e := s.Stage(ctx, a, scope, m, 0, f); e == nil {
					t.Fatal("stale target admitted")
				}
				return
			}
			if mode == "foreign" {
				a.OwnerID = "another-owner"
				if _, e := s.Stage(ctx, a, scope, m, 0, f); e == nil {
					t.Fatal("foreign canvas admitted")
				}
				return
			}
			if mode == "legacy" {
				digest, _ := scope.Digest()
				_, e := s.Projects.db.Exec(`INSERT INTO visual_segment_handoffs(owner_user_id,task_id,project_id,scope_sha256,state,nodes,created_at) VALUES(?,?,?,?,'commit','[]',?)`, a.OwnerID, scope.Task, scope.Target.Project, digest, stamp())
				if e != nil {
					t.Fatal(e)
				}
				if _, e = s.Status(ctx, a, scope); e == nil {
					t.Fatal("legacy unknown adopted")
				}
				var state string
				s.Projects.db.QueryRow(`SELECT state FROM visual_segment_handoffs WHERE task_id=?`, scope.Task).Scan(&state)
				if state != "commit" {
					t.Fatal("legacy task fabricated")
				}
				return
			}
			stagePrepare(t, s, a, scope, m, f)
			if mode == "wrong connection" {
				a.ID = uuid.NewString()
			} else {
				a.Refresh = func(context.Context) error { return errors.New("original grant revoked") }
			}
			if _, e := s.Commit(ctx, a, scope); e == nil {
				t.Fatal("unrelated authority committed")
			}
			canvas, e := s.Projects.Canvas(ctx, "owner", scope.Target.Project)
			if e != nil || canvas.Revision != 0 {
				t.Fatal("revoked/changed connection wrote canvas", e)
			}
		})
	}
}

func TestSegmentHandoffCorruptPublishedReceiptIsNotACompletionAcknowledgement(t *testing.T) {
	s, a, scope, m, f := segmentFixture(t, projectFresh)
	stagePrepare(t, s, a, scope, m, f)
	out, e := s.Commit(context.Background(), a, scope)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Projects.db.Exec(`UPDATE visual_segment_handoffs SET result=json_set(result,'$.receipt.asset_ids',json('["forged-copy"]')) WHERE owner_user_id=? AND task_id=?`, a.OwnerID, scope.Task)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Status(context.Background(), a, scope); e == nil {
		t.Fatal("corrupt receipt acknowledged completed")
	}
	canvas, e := s.Projects.Canvas(context.Background(), a.OwnerID, scope.Target.Project)
	if e != nil || canvas.Revision != 1 {
		t.Fatal(e)
	}
	var nodes []map[string]any
	json.Unmarshal(canvas.Nodes, &nodes)
	if nodes[0]["asset_id"] != out.AssetIDs[0] {
		t.Fatal("readonly validation repaired or rewrote original canvas")
	}
}
func TestSegmentHandoffIgnoredCanvasWriteRetainsCommitAndReadOnlyStatus(t *testing.T) {
	s, a, scope, m, f := segmentFixture(t, projectFresh)
	stagePrepare(t, s, a, scope, m, f)
	_, e := s.Projects.db.Exec(`CREATE TRIGGER ignore_handoff_canvas BEFORE UPDATE ON visual_canvas_documents BEGIN SELECT RAISE(IGNORE);END`)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Commit(context.Background(), a, scope); e == nil {
		t.Fatal("ignored write acknowledged completed")
	}
	status, e := s.Status(context.Background(), a, scope)
	if e != nil || status.State != "commit" || status.FilesState != "published" {
		t.Fatal(status, e)
	}
	var count int
	s.Projects.db.QueryRow(`SELECT count(*) FROM visual_node_outputs`).Scan(&count)
	if count != 0 {
		t.Fatal("failed canvas transaction leaked imported outputs")
	}
	_, e = s.Projects.db.Exec(`DROP TRIGGER ignore_handoff_canvas`)
	if e != nil {
		t.Fatal(e)
	}
	out, e := s.Commit(context.Background(), a, scope)
	if e != nil || out.State != "published" {
		t.Fatal(out, e)
	}
}
