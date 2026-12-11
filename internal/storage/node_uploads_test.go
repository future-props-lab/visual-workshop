package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func materialInput(data []byte) MaterialUpload {
	return MaterialUpload{RequestID: "explicit-material", Filename: "镜头.png", MIME: "image/png", Source: bytes.NewReader(data), ByteSize: int64(len(data)), X: 120, Y: 240}
}
func TestMaterialUploadPublishesOriginalNodeOutputAndReplay(t *testing.T) {
	f, p, data := projectFilesFixture(t)
	s := &NodeUploads{f, f.Projects}
	ctx := context.Background()
	in := materialInput(data)
	canvas, e := s.Material(ctx, "owner", p, in, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	var nodes []entityedit.Item
	if json.Unmarshal(canvas.Nodes, &nodes) != nil || len(nodes) != 1 || canvas.Revision != 1 {
		t.Fatal("node not saved", canvas)
	}
	asset := canvasItemString(nodes[0], "asset_id")
	output := canvasItemString(nodes[0], "final_output_id")
	if asset == "" || output == "" || canvasItemString(nodes[0], "kind") != "image" {
		t.Fatal(string(canvas.Nodes))
	}
	fd, a, e := f.Originals.Content(ctx, "owner", asset)
	if e != nil {
		t.Fatal(e)
	}
	got, e := io.ReadAll(fd)
	fd.Close()
	if e != nil || !bytes.Equal(data, got) || !a.ProjectID.Valid || a.ProjectID.String != p {
		t.Fatal("original", e)
	}
	status, e := s.Status(ctx, "owner", p, in.RequestID, projectFresh)
	if e != nil || status.State != "completed" || status.Canvas.Revision != 1 {
		t.Fatal(status, e)
	}
	replay, e := s.Material(ctx, "owner", p, in, projectFresh)
	if e != nil || !bytes.Equal(replay.Nodes, canvas.Nodes) {
		t.Fatal("receipt replay", e)
	}
	latest, e := f.Projects.Canvas(ctx, "owner", p)
	if e != nil || latest.Revision != 1 {
		t.Fatal("replayed canvas write", e)
	}
	var originals, outputs int
	f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&originals)
	f.Projects.db.QueryRow(`SELECT COUNT(*) FROM visual_node_outputs`).Scan(&outputs)
	if originals != 1 || outputs != 1 {
		t.Fatal("duplicate file/output", originals, outputs)
	}
	changed := in
	changed.X++
	if _, e = s.Material(ctx, "owner", p, changed, projectFresh); e == nil {
		t.Fatal("same operation changed placement")
	}
	if _, e = s.Status(ctx, "other-owner", p, in.RequestID, projectFresh); e == nil {
		t.Fatal("foreign receipt")
	}
	if _, e = s.Status(ctx, "owner", p, in.RequestID, func(context.Context) error { return errors.New("revoked") }); e == nil {
		t.Fatal("revoked receipt")
	}
}

func TestMaterialUploadBusinessRollbackRetainsKnownOriginalAndCanBeExplicitlyReconciled(t *testing.T) {
	f, p, data := projectFilesFixture(t)
	s := &NodeUploads{f, f.Projects}
	ctx := context.Background()
	in := materialInput(data)
	if _, e := f.Projects.db.Exec(`CREATE TRIGGER refuse_material BEFORE INSERT ON visual_node_outputs BEGIN SELECT RAISE(IGNORE); END`); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Material(ctx, "owner", p, in, projectFresh); e == nil {
		t.Fatal("ignored output acknowledged")
	}
	current, e := f.Projects.Canvas(ctx, "owner", p)
	if e != nil || current.Revision != 0 {
		t.Fatal("partial canvas commit", e)
	}
	status, e := s.Status(ctx, "owner", p, in.RequestID, projectFresh)
	if e != nil || status.State != "pending" || status.Canvas != nil {
		t.Fatal("failed publication acknowledged", status, e)
	}
	var originals int
	f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&originals)
	if originals != 1 {
		t.Fatal("lost retained original", originals)
	}
	if _, e = f.Projects.db.Exec(`DROP TRIGGER refuse_material`); e != nil {
		t.Fatal(e)
	}
	// Existing pending receipt may only look up the exact known uploaded original.
	canvas, e := s.Material(ctx, "owner", p, in, projectFresh)
	if e != nil || canvas.Revision != 1 {
		t.Fatal("known result recovery", e)
	}
	f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&originals)
	if originals != 1 {
		t.Fatal("restaged original")
	}
}

func TestMaterialUploadPendingWithoutOriginalDoesNotRestage(t *testing.T) {
	f, p, data := projectFilesFixture(t)
	s := &NodeUploads{f, f.Projects}
	ctx := context.Background()
	in := materialInput(data)
	// Revoke on the UploadProject recheck, after business admission is durable.
	calls := 0
	_, e := s.Material(ctx, "owner", p, in, func(context.Context) error {
		calls++
		if calls >= 2 {
			return errors.New("revoked before original")
		}
		return nil
	})
	if e == nil {
		t.Fatal("revoked upload")
	}
	if _, e = s.Material(ctx, "owner", p, in, projectFresh); e == nil {
		t.Fatal("old admission re-staged without known receipt")
	}
	var originals int
	f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&originals)
	if originals != 0 {
		t.Fatal("unknown restaged", originals)
	}
}

func TestMaterialUploadConcurrentSingleOriginalAndOutput(t *testing.T) {
	f, p, data := projectFilesFixture(t)
	s := &NodeUploads{f, f.Projects}
	ctx := context.Background()
	in := materialInput(data)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, _ = s.Material(ctx, "owner", p, in, projectFresh) })
	}
	wg.Wait()
	status, e := s.Status(ctx, "owner", p, in.RequestID, projectFresh)
	if e != nil || status.State != "completed" {
		t.Fatal(status, e)
	}
	var files, outputs int
	f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&files)
	f.Projects.db.QueryRow(`SELECT COUNT(*) FROM visual_node_outputs`).Scan(&outputs)
	if files != 1 || outputs != 1 {
		t.Fatal("duplicate concurrent result", files, outputs)
	}
}

func TestMaterialUploadRejectsInvalidTargetBeforeOriginal(t *testing.T) {
	for _, scenario := range []string{"position", "category", "group", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f, p, data := projectFilesFixture(t)
			s := &NodeUploads{f, f.Projects}
			in := materialInput(data)
			switch scenario {
			case "position":
				in.X = 1000001
			case "category":
				in.CategoryID = "missing"
			case "group":
				in.Group = "missing"
			case "stale":
				in.Expected = 1
			}
			if _, e := s.Material(context.Background(), "owner", p, in, projectFresh); e == nil {
				t.Fatal("invalid target accepted")
			}
			var n int
			f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&n)
			if n != 0 {
				t.Fatal("invalid input stored original")
			}
		})
	}
}

var _ project.MaterialUpload = MaterialUpload{}

func TestMaterialUploadRejectsRewrittenAdmissionReceiptAndCanvas(t *testing.T) {
	for _, phase := range []string{"admission", "receipt", "canvas"} {
		t.Run(phase, func(t *testing.T) {
			f, p, data := projectFilesFixture(t)
			s := &NodeUploads{f, f.Projects}
			ctx := context.Background()
			trigger := `CREATE TRIGGER rewrite_pending AFTER INSERT ON project_operation_receipts WHEN json_extract(NEW.result,'$.kind')='material-upload' BEGIN UPDATE project_operation_receipts SET fingerprint=printf('%064d',0) WHERE owner_user_id=NEW.owner_user_id AND resource_kind=NEW.resource_kind AND resource_id=NEW.resource_id AND request_id=NEW.request_id; END`
			if phase == "receipt" {
				trigger = `CREATE TRIGGER rewrite_completed AFTER UPDATE OF result ON project_operation_receipts WHEN (json_extract(NEW.result,'$.kind')='material-upload' AND json_extract(NEW.result,'$.state')='completed') OR (json_extract(NEW.result,'$.__fpl_go_receipt__.schema_version')=2 AND json_extract(NEW.result,'$.__fpl_go_receipt__.state')='completed') BEGIN UPDATE project_operation_receipts SET result='{}' WHERE owner_user_id=NEW.owner_user_id AND resource_kind=NEW.resource_kind AND resource_id=NEW.resource_id AND request_id=NEW.request_id; END`
			}
			if phase == "canvas" {
				trigger = `CREATE TRIGGER rewrite_canvas AFTER UPDATE OF nodes ON visual_canvas_documents BEGIN UPDATE visual_canvas_documents SET nodes='[]' WHERE project_id=NEW.project_id; END`
			}
			if _, e := f.Projects.db.Exec(trigger); e != nil {
				t.Fatal(e)
			}
			if _, e := s.Material(ctx, "owner", p, materialInput(data), projectFresh); e == nil {
				t.Fatal("rewritten fact acknowledged")
			}
			current, e := f.Projects.Canvas(ctx, "owner", p)
			if e != nil || current.Revision != 0 {
				t.Fatal("partial canvas survived", e)
			}
			var files int
			f.DB.QueryRow(`SELECT COUNT(*) FROM visual_assets`).Scan(&files)
			if phase == "admission" && files != 0 {
				t.Fatal("rewritten admission minted original")
			}
			if phase != "admission" && files != 1 {
				t.Fatal("lost known original after canvas rollback")
			}
		})
	}
}
