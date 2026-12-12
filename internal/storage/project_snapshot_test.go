package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/google/uuid"
)

func snapshotFixture(t *testing.T) (*ProjectSnapshots, *Projects, *ProjectFiles, string, string) {
	t.Helper()
	files, projectID, data := projectFilesFixture(t)
	ctx := context.Background()
	image, err := files.UploadProject(ctx, "owner", projectID, projectInput(data, "snapshot-image"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	output := uuid.NewString()
	nodes := `[{"id":"text","title":"文字","kind":"text","position":{"x":0,"y":0},"text":"正文","final_output_id":"` + output + `","final_version":1,"output_sequence":1},{"id":"image","title":"图","kind":"image","position":{"x":10,"y":0},"asset_id":"` + image.ID + `"}]`
	edges := `[{"id":"edge","source_node_id":"text","target_node_id":"image","binding":"final","purpose":"reference"}]`
	if _, err := files.Projects.db.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,edges=? WHERE project_id=?`, nodes, edges, projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,text,source,source_key,input_snapshot,is_final,created_at) VALUES(?,?,'text',1,'text','正文','text',?,'[]',1,?)`, output, projectID, uuid.NewString(), stamp()); err != nil {
		t.Fatal(err)
	}
	setting := uuid.NewString()
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,'character','主角','红色外套',NULL,0)`, setting, projectID); err != nil {
		t.Fatal(err)
	}
	episodes := dialogueScript(setting, `{"id":"`+uuid.NewString()+`","kind":"narrative","text":"正文"}`)
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,1)`, projectID, episodes); err != nil {
		t.Fatal(err)
	}
	draft := `{"title":"标准","criteria":[{"reference_asset_ids":["` + image.ID + `"]}],"node_ids":["image"]}`
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_acceptance_standards(project_id,owner_user_id,draft,published_version,required,revision) VALUES(?,'owner',?,1,0,0)`, projectID, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_acceptance_standard_versions(id,owner_user_id,project_id,version,document,created_at) VALUES(?,'owner',?,1,?,?)`, uuid.NewString(), projectID, draft, stamp()); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	return &ProjectSnapshots{Projects: files.Projects, Files: files, Temporary: root}, files.Projects, files, projectID, image.ID
}

func TestProjectSnapshotExportAndImport(t *testing.T) {
	snapshots, projects, files, projectID, image := snapshotFixture(t)
	ctx := context.Background()
	file, name, err := snapshots.Export(ctx, "owner", projectID, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if name == "" {
		t.Fatal("missing download name")
	}
	imported, warnings, err := snapshots.Import(ctx, "owner", file, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatal(warnings)
	}
	if imported.ID == projectID || imported.Title != "项目上传" || imported.Kind != "canvas" {
		t.Fatal(imported)
	}
	assertSnapshotReferences(t, snapshots, imported.ID)
	canvas, err := projects.Canvas(ctx, "owner", imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal(canvas.Nodes, &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0]["id"] == "text" || nodes[1]["id"] == "image" {
		t.Fatal(nodes)
	}
	var edges []map[string]any
	if err := json.Unmarshal(canvas.Edges, &edges); err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0]["source_node_id"] != nodes[0]["id"] || edges[0]["target_node_id"] != nodes[1]["id"] {
		t.Fatal(edges)
	}
	imageAsset, _ := nodes[1]["asset_id"].(string)
	if imageAsset == "" || imageAsset == image {
		t.Fatal(imageAsset)
	}
	assets, err := files.Originals.ProjectFiles(ctx, "owner", imported.ID, assets.VisualProject)
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 1 || assets[0].ID != imageAsset {
		t.Fatal(assets)
	}
	var outputs int
	if err := projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_node_outputs WHERE project_id=? AND node_id=? AND is_final=1`, imported.ID, nodes[0]["id"]).Scan(&outputs); err != nil || outputs != 1 {
		t.Fatal(outputs, err)
	}
	var settings int
	if err := projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_project_settings WHERE project_id=?`, imported.ID).Scan(&settings); err != nil || settings != 1 {
		t.Fatal(settings, err)
	}
	var criteria string
	if err := projects.db.QueryRowContext(ctx, `SELECT draft FROM visual_acceptance_standards WHERE project_id=?`, imported.ID).Scan(&criteria); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(criteria, imageAsset) || strings.Contains(criteria, image) {
		t.Fatal(criteria)
	}
	again, _, err := snapshots.Import(ctx, "owner", file, projectFresh)
	if err != nil || again.ID != imported.ID {
		t.Fatal("reimport not idempotent", again, err)
	}
}
