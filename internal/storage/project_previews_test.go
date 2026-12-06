package storage

import (
	"context"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"strings"
	"testing"
)

func TestProjectPreviewsUseOnlyCurrentNodeSelectionsAndNeverOtherOwners(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, e := s.Create(ctx, "owner", "preview", project.CreateInput{Title: "Preview", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	nodes := `[{"id":"chosen","kind":"image","final_output_id":"chosen-output"},{"id":"original","kind":"video","asset_id":"original-video"},{"id":"text","kind":"text","text":"原来的封面文字"}]`
	if _, e = s.db.Exec(`UPDATE visual_canvas_documents SET nodes=?,revision=7 WHERE project_id=?`, nodes, p.ID); e != nil {
		t.Fatal(e)
	}
	for i, row := range [][5]string{{"chosen-output", "chosen", "selected", "image", "0"}, {"old-output", "chosen", "superseded", "image", "1"}, {"removed-output", "removed-node", "deleted-node-history", "image", "1"}} {
		if _, e = s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,input_snapshot,is_final,created_at) VALUES(?,?,?,?,?,?,'uploaded',?,'[]',?,?)`, row[0], p.ID, row[1], i+1, row[3], row[2], row[0], row[4], stamp()); e != nil {
			t.Fatal(e)
		}
	}
	list, e := s.List(ctx, "owner")
	if e != nil || len(list) != 1 {
		t.Fatal(e)
	}
	preview := list[0].Preview.(map[string]any)
	urls := preview["urls"].([]string)
	if len(urls) != 2 || !strings.Contains(urls[0], "/selected/") || !strings.Contains(urls[1], "/original-video/") || preview["text"] != "原来的封面文字" {
		t.Fatal(preview)
	}
	if foreign, e := s.List(ctx, "foreign"); e != nil || len(foreign) != 0 {
		t.Fatal("foreign preview", e)
	}
	if _, e = s.db.Exec(`UPDATE visual_canvas_documents SET nodes='[]',revision=8 WHERE project_id=?`, p.ID); e != nil {
		t.Fatal(e)
	}
	empty, e := s.List(ctx, "owner")
	if e != nil {
		t.Fatal(e)
	}
	next := empty[0].Preview.(map[string]any)
	if next["kind"] != "empty" || next["version"] == preview["version"] {
		t.Fatal("removed nodes remained in preview", next)
	}
}
