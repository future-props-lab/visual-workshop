package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func textCanvasInput(t *testing.T, revision int, text string) project.CanvasInput {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"expected_revision": revision, "nodes": []any{map[string]any{"id": "text-1", "kind": "text", "title": "Text", "text": text, "position": map[string]int{"x": 1, "y": 2}}}, "edges": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	input, err := project.DecodeCanvas(raw)
	if err != nil {
		t.Fatal(err)
	}
	return input
}
func createCanvasProject(t *testing.T, s *Projects) project.Project {
	t.Helper()
	out, err := (project.Service{Repository: s}).Create(context.Background(), "owner", "canvas-project", project.CreateInput{Title: "Canvas", Kind: "canvas"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTextCanvasWritePersistsCASOwnerAndReferenceOutcome(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	input := textCanvasInput(t, 0, "持久正文")
	saved, err := s.PutCanvas(ctx, "owner", p.ID, input, fresh)
	if err != nil || saved.Revision != 1 {
		t.Fatal("save", err)
	}
	read, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil || read.Revision != 1 || !strings.Contains(string(read.Nodes), "持久正文") {
		t.Fatal("persistence", err)
	}
	if _, err := s.PutCanvas(ctx, "owner", p.ID, input, fresh); err == nil {
		t.Fatal("stale replacement accepted")
	} else {
		var conflict *fault.Error
		if !errors.As(err, &conflict) || conflict.Status != 409 || !strings.Contains(string(conflict.Current), "持久正文") {
			t.Fatal("conflict omitted current draft", err)
		}
	}
	if _, err := s.PutCanvas(ctx, "foreign", p.ID, textCanvasInput(t, 1, "foreign"), fresh); err == nil {
		t.Fatal("cross owner write")
	}
	if _, err := s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 1, "revoked"), func(context.Context) error { return errors.New("synthetic revocation") }); err == nil {
		t.Fatal("revoked after prepare accepted")
	}
	read, err = s.Canvas(ctx, "owner", p.ID)
	if err != nil || read.Revision != 1 || strings.Contains(string(read.Nodes), "revoked") {
		t.Fatal("authorization rollback failed", err)
	}
	var pending int
	if err := s.db.QueryRow(`SELECT count(*) FROM visual_canvas_reference_mutations WHERE state!='delivered'`).Scan(&pending); err != nil || pending != 0 {
		t.Fatal("retention outcome not delivered", err, pending)
	}
}

func TestCanvasRechecksSegmentReservationAfterExternalPreparation(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	_, err := s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 0, "blocked"), func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, `INSERT INTO visual_segment_handoffs(owner_user_id,task_id,project_id,scope_sha256,state,nodes,created_at) VALUES('owner','synthetic-handoff',?,?,'prepared','[]',?)`, p.ID, strings.Repeat("a", 64), stamp())
		return err
	})
	var conflict *fault.Error
	if !errors.As(err, &conflict) || conflict.Code != "segment_target_reserved" {
		t.Fatal("target fence lost", err)
	}
	read, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil || read.Revision != 0 || string(read.Nodes) != "[]" {
		t.Fatal("blocked canvas mutated", err)
	}
}

func TestConcurrentTextReplacementsPublishOneVersion(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	input := textCanvasInput(t, 0, "concurrent")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, err := s.PutCanvas(context.Background(), "owner", p.ID, input, func(context.Context) error { return nil })
			results <- err
		})
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			var conflict *fault.Error
			if !errors.As(err, &conflict) || conflict.Status != 409 {
				t.Fatal("unexpected conflict", err)
			}
		}
	}
	if successes != 1 {
		t.Fatal("CAS admitted multiple writes", successes)
	}
	current, err := s.Canvas(context.Background(), "owner", p.ID)
	if err != nil || current.Revision != 1 {
		t.Fatal("CAS revision", err)
	}
}

func TestCanvasTextSaveKeepsExistingOutputLedger(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,text,source,source_key,input_snapshot,is_final,created_at,input_revision) VALUES('historical-output',?,'text-1',1,'text','Original','uploaded','original','[]',0,?,NULL)`, p.ID, stamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 0, "new live draft"), func(context.Context) error { return nil }); err != nil {
		t.Fatal("existing history blocked a valid save", err)
	}
	var text string
	if err := s.db.QueryRow(`SELECT text FROM visual_node_outputs WHERE id='historical-output'`).Scan(&text); err != nil || text != "Original" {
		t.Fatal("history lost", err)
	}
	current, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil || current.Revision != 1 || !strings.Contains(string(current.Nodes), "new live draft") {
		t.Fatal("live draft was not saved independently of historical text", err)
	}
}
