package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func nodeOutputFixture(t *testing.T) (NodeOutputWrites, *Projects, project.Project) {
	t.Helper()
	s := fixture(t)
	p := createCanvasProject(t, s)
	return NodeOutputWrites{Projects: s}, s, p
}

func canvasNode(t *testing.T, s *Projects, projectID, nodeID string) (project.Canvas, map[string]any) {
	t.Helper()
	canvas, err := s.Canvas(context.Background(), "owner", projectID)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal(canvas.Nodes, &nodes); err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if node["id"] == nodeID {
			return canvas, node
		}
	}
	t.Fatalf("node %s missing", nodeID)
	return canvas, nil
}

type storedOutput struct {
	ID      string
	Version int64
	Final   bool
	Source  string
	Text    string
}

func projectOutputs(t *testing.T, s *Projects, projectID, nodeID string) []storedOutput {
	t.Helper()
	rows, err := s.db.Query(`SELECT id,version,is_final,source,COALESCE(text,'') FROM visual_node_outputs WHERE project_id=? AND node_id=? ORDER BY version`, projectID, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []storedOutput{}
	for rows.Next() {
		var item storedOutput
		var final int64
		if err := rows.Scan(&item.ID, &item.Version, &final, &item.Source, &item.Text); err != nil {
			t.Fatal(err)
		}
		item.Final = final == 1
		out = append(out, item)
	}
	return out
}

func outputError(t *testing.T, err error, code string) {
	t.Helper()
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestAppendTextOutputSwitchesFinalAndRejectsStaleRevision(t *testing.T) {
	w, s, p := nodeOutputFixture(t)
	ctx := context.Background()
	if _, err := s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 0, "初始"), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	expected := int64(1)
	text := "第一次"
	saved, err := w.AppendOutput(ctx, "owner", p.ID, "text-1", NodeOutputCreateInput{Expected: &expected, Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 2 {
		t.Fatal(saved.Revision)
	}
	_, node := canvasNode(t, s, p.ID, "text-1")
	if node["text"] != text {
		t.Fatal(node["text"])
	}
	first := node["final_output_id"].(string)
	if first == "" || node["final_version"] != float64(1) || node["approved"] != false {
		t.Fatal(node)
	}
	expected = 2
	text = "第二次"
	saved, err = w.AppendOutput(ctx, "owner", p.ID, "text-1", NodeOutputCreateInput{Expected: &expected, Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	rows := projectOutputs(t, s, p.ID, "text-1")
	if len(rows) != 2 || rows[0].Final || !rows[1].Final || rows[1].Version != 2 || rows[1].Text != "第二次" || rows[1].Source != "text" {
		t.Fatal(rows)
	}
	stale := int64(1)
	if _, err := w.AppendOutput(ctx, "owner", p.ID, "text-1", NodeOutputCreateInput{Expected: &stale, Text: &text}); err == nil {
		t.Fatal("stale append accepted")
	} else {
		outputError(t, err, "canvas_revision_conflict")
		var problem *fault.Error
		errors.As(err, &problem)
		if !strings.Contains(string(problem.Current), "第二次") {
			t.Fatal("conflict omitted current canvas")
		}
	}
	result, err := w.SetFinalOutput(ctx, "owner", p.ID, "text-1", NodeFinalOutputInput{Expected: &saved.Revision, OutputID: first})
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != saved.Revision+1 {
		t.Fatal(result.Revision)
	}
	_, node = canvasNode(t, s, p.ID, "text-1")
	if node["final_output_id"] != first || node["final_version"] != float64(1) || node["text"] != "第一次" {
		t.Fatal(node)
	}
	rows = projectOutputs(t, s, p.ID, "text-1")
	if !rows[0].Final || rows[1].Final {
		t.Fatal(rows)
	}
}

func TestDeleteFinalTextOutputRequiresSwitchFirst(t *testing.T) {
	w, s, p := nodeOutputFixture(t)
	ctx := context.Background()
	if _, err := s.PutCanvas(ctx, "owner", p.ID, textCanvasInput(t, 0, "初始"), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	expected := int64(1)
	text := "正文"
	saved, err := w.AppendOutput(ctx, "owner", p.ID, "text-1", NodeOutputCreateInput{Expected: &expected, Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	rows := projectOutputs(t, s, p.ID, "text-1")
	if _, err := w.DeleteOutput(ctx, "owner", p.ID, "text-1", rows[0].ID, saved.Revision); err == nil {
		t.Fatal("final text output deleted")
	} else {
		outputError(t, err, "output_in_use")
	}
}

func mediaOutputFixture(t *testing.T) (NodeOutputWrites, *Projects, project.Project, string) {
	t.Helper()
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	asset := canvasImage(t, files, db, p.ID, "media-image", true)
	current, err := s.Canvas(context.Background(), "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutCanvas(context.Background(), "owner", p.ID, canvasMediaInput(t, current, asset, "image"), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	return NodeOutputWrites{Projects: s}, s, p, asset
}

func TestAppendMediaOutputAndDeleteFinalFallsBack(t *testing.T) {
	w, s, p, asset := mediaOutputFixture(t)
	ctx := context.Background()
	canvas, _ := canvasNode(t, s, p.ID, "media")
	expected := canvas.Revision
	saved, err := w.AppendOutput(ctx, "owner", p.ID, "media", NodeOutputCreateInput{Expected: &expected, AssetID: &asset})
	if err != nil {
		t.Fatal(err)
	}
	rows := projectOutputs(t, s, p.ID, "media")
	if len(rows) != 2 || !rows[1].Final || rows[1].Version != 2 || rows[1].Source != "uploaded" {
		t.Fatal(rows)
	}
	if _, node := canvasNode(t, s, p.ID, "media"); node["final_output_id"] != rows[1].ID {
		t.Fatal(node)
	}
	if _, err := w.DeleteOutput(ctx, "owner", p.ID, "media", rows[1].ID, saved.Revision); err != nil {
		t.Fatal(err)
	}
	rows = projectOutputs(t, s, p.ID, "media")
	if len(rows) != 1 || !rows[0].Final {
		t.Fatal(rows)
	}
	canvas, node := canvasNode(t, s, p.ID, "media")
	if node["final_output_id"] != rows[0].ID || node["final_version"] != float64(1) || node["asset_id"] != asset {
		t.Fatal(node)
	}
	if canvas.Revision != saved.Revision+1 {
		t.Fatal(canvas.Revision)
	}
}

func TestDeleteOutputRefusesFixedReference(t *testing.T) {
	w, s, p, _ := mediaOutputFixture(t)
	ctx := context.Background()
	rows := projectOutputs(t, s, p.ID, "media")
	canvas, _ := canvasNode(t, s, p.ID, "media")
	edges := `[{"id":"e1","source_node_id":"media","target_node_id":"other","output_id":"` + rows[0].ID + `","binding":"fixed"}]`
	if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET edges=? WHERE project_id=?`, edges, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeleteOutput(ctx, "owner", p.ID, "media", rows[0].ID, canvas.Revision); err == nil {
		t.Fatal("fixed output deleted")
	} else {
		outputError(t, err, "output_in_use")
	}
}

func insertTask(t *testing.T, s *Projects, projectID, id, nodeID, payload, revision string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,canvas_node_id,status,progress,revision,input_revision,created_at,updated_at) VALUES(?,? ,?,'synthetic','image','Synthetic','none',?,?,'succeeded',100,0,?,?,?)`,
		id, "owner", projectID, payload, nodeID, revision, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
}

func TestOutputInputCandidatesAndBinding(t *testing.T) {
	w, s, p, _ := mediaOutputFixture(t)
	ctx := context.Background()
	rows := projectOutputs(t, s, p.ID, "media")
	complete := `{"id":"revision-1","kind":"image","status":"complete","draft":{},"references":{"incoming_edges":[]},"resolved_inputs":[]}`
	insertTask(t, s, p.ID, "task-1", "media", `{"prompt":"日落","reference_asset_ids":[]}`, complete)
	candidates, err := w.InputCandidates(ctx, "owner", p.ID, "media", rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []struct {
			TaskID string `json:"generation_task_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(candidates, &list); err != nil || len(list.Items) != 1 || list.Items[0].TaskID != "task-1" {
		t.Fatal(string(candidates), err)
	}
	canvas, _ := canvasNode(t, s, p.ID, "media")
	if _, err := s.db.Exec(`UPDATE visual_node_outputs SET input_revision=NULL,generation_task_id=NULL WHERE project_id=? AND node_id='media' AND id=?`, p.ID, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	expected := canvas.Revision
	if _, err := w.BindOutput(ctx, "owner", p.ID, "media", rows[0].ID, NodeOutputBindingInput{Expected: &expected, TaskID: "task-1"}); err != nil {
		t.Fatal(err)
	}
	var bound string
	if err := s.db.QueryRow(`SELECT COALESCE(input_revision,'') FROM visual_node_outputs WHERE project_id=? AND id=?`, p.ID, rows[0].ID).Scan(&bound); err != nil || !strings.Contains(bound, "revision-1") {
		t.Fatal(bound, err)
	}
	canvas, _ = canvasNode(t, s, p.ID, "media")
	if canvas.Revision != expected+1 {
		t.Fatal(canvas.Revision)
	}
	if _, err := w.BindOutput(ctx, "owner", p.ID, "media", rows[0].ID, NodeOutputBindingInput{Expected: &canvas.Revision, TaskID: "task-1"}); err != nil {
		t.Fatal("repeat bind", err)
	}
	if _, err := s.db.Exec(`UPDATE visual_node_outputs SET source='generated',generation_task_id='other-task',input_revision=NULL WHERE project_id=? AND id=?`, p.ID, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	canvas, _ = canvasNode(t, s, p.ID, "media")
	next := canvas.Revision
	if _, err := w.BindOutput(ctx, "owner", p.ID, "media", rows[0].ID, NodeOutputBindingInput{Expected: &next, TaskID: "task-1"}); err == nil {
		t.Fatal("mismatched generated output bound")
	} else {
		outputError(t, err, "input_binding_mismatch")
	}
	insertTask(t, s, p.ID, "task-2", "media", `{}`, `null`)
	if _, err := s.db.Exec(`UPDATE visual_node_outputs SET source='uploaded',generation_task_id=NULL,input_revision=NULL WHERE project_id=? AND id=?`, p.ID, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	canvas, _ = canvasNode(t, s, p.ID, "media")
	incomplete := canvas.Revision
	if _, err := w.BindOutput(ctx, "owner", p.ID, "media", rows[0].ID, NodeOutputBindingInput{Expected: &incomplete, TaskID: "task-2"}); err == nil {
		t.Fatal("incomplete task bound")
	} else {
		outputError(t, err, "input_history_incomplete")
	}
}
