package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func copyFixture(t *testing.T) (*ProjectCopies, *Projects, string, string, []byte) {
	t.Helper()
	files, source, data := projectFilesFixture(t)
	ctx := context.Background()
	uploaded, err := files.UploadProject(ctx, "owner", source, projectInput(data, "copy-source"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.DB.ExecContext(ctx, `INSERT INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES('folder-source','owner',?,NULL,'素材',0,'2026-01-01T00:00:00.000000Z','2026-01-01T00:00:00.000000Z')`, source); err != nil {
		t.Fatal(err)
	}
	if _, err := files.DB.ExecContext(ctx, `UPDATE visual_assets SET folder_id='folder-source' WHERE id=?`, uploaded.ID); err != nil {
		t.Fatal(err)
	}
	nodes := fmt.Sprintf(`[{"id":"n1","kind":"image","asset_id":%q,"approved":true,"final_output_id":"o1","final_version":2,"output_sequence":1},{"id":"n2","kind":"image","asset_id":"result","generation_task_id":"t1","generation_draft":{"reference_asset_ids":[%q]}}]`, uploaded.ID, uploaded.ID)
	if _, err := files.Projects.db.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,edges=? WHERE project_id=?`, nodes, `[{"id":"e1","from_node_id":"n1","to_node_id":"n2","binding":"fixed","output_id":"o1"}]`, source); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES('setting-1',?,'character','主角','{}',NULL,3)`, source); err != nil {
		t.Fatal(err)
	}
	script, _ := json.Marshal([]any{map[string]any{"scenes": []any{map[string]any{"shots": []any{map[string]any{"setting_ids": []string{"setting-1"}}}}}}})
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,4)`, source, string(script)); err != nil {
		t.Fatal(err)
	}
	standard := fmt.Sprintf(`{"title":"标准","criteria":[{"reference_asset_ids":[%q]}],"node_ids":["n1"]}`, uploaded.ID)
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_acceptance_standards(project_id,owner_user_id,draft,published_version,required,revision) VALUES(?,'owner',?,0,1,2)`, source, standard); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_acceptance_standard_versions(id,owner_user_id,project_id,version,document,created_at) VALUES('version-1','owner',?,1,?,'2026-01-01T00:00:00.000000Z')`, source, standard); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Projects.db.ExecContext(ctx, `INSERT INTO visual_node_acceptance_bindings(id,owner_user_id,project_id,node_id,scheme_id,revision) VALUES('binding-1','owner',?,'n1',NULL,0)`, source); err != nil {
		t.Fatal(err)
	}
	return &ProjectCopies{Projects: files.Projects, Files: files}, files.Projects, source, uploaded.ID, data
}

func projectAssetIDs(t *testing.T, db *sql.DB, project string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT id FROM visual_assets WHERE owner_user_id='owner' AND project_id=? ORDER BY id`, project)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func TestProjectCopyDuplicatesDesignInputs(t *testing.T) {
	copies, projects, source, sourceAsset, data := copyFixture(t)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	copied, warnings, err := copies.Copy(ctx, "owner", source, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c11", fresh)
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID == source || copied.Title != "项目上传（副本）" || copied.Status != "draft" || copied.Revision != 0 {
		t.Fatal(copied)
	}
	if len(warnings) != 1 || warnings[0].Code != "design_bindings_follow_nodes" {
		t.Fatal(warnings)
	}
	assets := projectAssetIDs(t, copies.Files.DB, copied.ID)
	if len(assets) != 1 || assets[0] == sourceAsset {
		t.Fatal(assets)
	}
	content, file, err := copies.Files.Originals.Content(ctx, "owner", assets[0])
	if err != nil {
		t.Fatal(err)
	}
	content.Close()
	if file.ByteSize != int64(len(data)) || !file.FolderID.Valid || file.FolderID.String == "folder-source" {
		t.Fatal(file)
	}
	canvas, err := projects.Canvas(ctx, "owner", copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal(canvas.Nodes, &nodes); err != nil {
		t.Fatal(err)
	}
	if nodes[0]["asset_id"] != assets[0] || nodes[0]["approved"] != false || nodes[0]["final_output_id"] != nil {
		t.Fatal(nodes[0])
	}
	if nodes[1]["asset_id"] != nil || nodes[1]["generation_task_id"] != nil {
		t.Fatal(nodes[1])
	}
	var edges []map[string]any
	json.Unmarshal(canvas.Edges, &edges)
	if edges[0]["binding"] != "final" || edges[0]["output_id"] != nil {
		t.Fatal(edges[0])
	}
	var settingID string
	if err := projects.db.QueryRowContext(ctx, `SELECT id FROM visual_project_settings WHERE project_id=?`, copied.ID).Scan(&settingID); err != nil || settingID == "setting-1" {
		t.Fatal(settingID, err)
	}
	var revision int64
	if err := projects.db.QueryRowContext(ctx, `SELECT revision FROM visual_project_settings WHERE project_id=?`, copied.ID).Scan(&revision); err != nil || revision != 0 {
		t.Fatal(revision, err)
	}
	var storedEpisodes string
	if err := projects.db.QueryRowContext(ctx, `SELECT episodes FROM visual_scripts WHERE project_id=?`, copied.ID).Scan(&storedEpisodes); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedEpisodes, "setting-1") || !strings.Contains(storedEpisodes, settingID) {
		t.Fatal(storedEpisodes)
	}
	var draft string
	var required bool
	if err := projects.db.QueryRowContext(ctx, `SELECT draft,required FROM visual_acceptance_standards WHERE project_id=?`, copied.ID).Scan(&draft, &required); err != nil {
		t.Fatal(err)
	}
	if required || strings.Contains(draft, sourceAsset) || !strings.Contains(draft, assets[0]) {
		t.Fatal(draft, required)
	}
	var refs int
	if err := projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_acceptance_asset_references WHERE project_id=? AND asset_id=?`, copied.ID, assets[0]).Scan(&refs); err != nil || refs != 1 {
		t.Fatal(refs, err)
	}
	again, _, err := copies.Copy(ctx, "owner", source, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c11", fresh)
	if err != nil || again.ID != copied.ID {
		t.Fatal("replay", err, again)
	}
	if _, _, err := copies.Copy(ctx, "owner", source, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c12", func(context.Context) error { return errors.New("revoked") }); err == nil {
		t.Fatal("revoked copy succeeded")
	}
	if list := projectAssetIDs(t, copies.Files.DB, copied.ID); len(list) != 1 {
		t.Fatal("revoked copy left assets", list)
	}
}

func TestProjectCopyRejectsCrossOwnerAndRequestReuse(t *testing.T) {
	copies, projects, source, _, _ := copyFixture(t)
	ctx := context.Background()
	if _, _, err := copies.Copy(ctx, "other", source, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c21", projectFresh); err == nil {
		t.Fatal("cross owner copy")
	}
	other, err := projects.Create(ctx, "owner", "second", project.CreateInput{Title: "另一个", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := copies.Copy(ctx, "owner", source, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c22", projectFresh); err != nil {
		t.Fatal(err)
	}
	_, _, err = copies.Copy(ctx, "owner", other.ID, "9f8b2b64-1f2e-4c3a-8a55-2f6b7d1e0c22", projectFresh)
	var problem *fault.Error
	if err == nil || !errors.As(err, &problem) || problem.Code != "copy_request_conflict" {
		t.Fatal(err)
	}
}

func TestProjectCopyFirstCanvasEdit(t *testing.T) {
	copies, projects, source, _, _ := copyFixture(t)
	ctx := t.Context()
	duplicate, _, err := copies.Copy(ctx, "owner", source, "first-edit", projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	before, err := projects.Canvas(ctx, "owner", duplicate.ID)
	if err != nil || before.Revision != 0 {
		t.Fatal(before.Revision, err)
	}
	checkProjection := func(want int64) {
		t.Helper()
		var got int64
		err := copies.Files.DB.QueryRow("SELECT resource_revision FROM asset_reference_sets WHERE owner_user_id='owner' AND service_id='visual' AND resource_kind='canvas' AND resource_id=?", duplicate.ID).Scan(&got)
		if err != nil || got != want {
			t.Fatalf("reference revision=%d, want %d: %v", got, want, err)
		}
	}
	checkProjection(0)
	after, err := projects.PutCanvas(ctx, "owner", duplicate.ID, textCanvasInput(t, 0, "new text"), projectFresh)
	if err != nil || after.Revision != 1 {
		t.Fatal(after.Revision, err)
	}
	checkProjection(1)
	_, err = projects.PutCanvas(ctx, "owner", duplicate.ID, textCanvasInput(t, 0, "stale"), projectFresh)
	var conflict *fault.Error
	if !errors.As(err, &conflict) || conflict.Status != 409 || !strings.Contains(string(conflict.Current), "new text") {
		t.Fatal("stale revision did not return the saved canvas", err)
	}
	again, _, err := copies.Copy(ctx, "owner", source, "first-edit", projectFresh)
	if err != nil || again.ID != duplicate.ID {
		t.Fatal("unexpected copy replay", err)
	}
	latest, err := projects.Canvas(ctx, "owner", again.ID)
	if err != nil || latest.Revision != 1 || !strings.Contains(string(latest.Nodes), "new text") {
		t.Fatal("replay changed edited canvas", err)
	}
}

func TestProjectCopyIgnoredWriteCanRetrySameRequest(t *testing.T) {
	for _, tc := range []struct{ name, action string }{
		{"initialize", "INSERT ON visual_canvas_documents"},
		{"canvas", "UPDATE OF nodes ON visual_canvas_documents"},
		{"settings", "INSERT ON visual_project_settings"},
		{"receipt", "UPDATE OF copy_scope ON visual_project_copies WHEN NEW.copy_scope='design-v1'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			copies, projects, source, _, _ := copyFixture(t)
			if _, err := projects.db.Exec("CREATE TRIGGER ignore_copy BEFORE " + tc.action + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			if _, _, err := copies.Copy(ctx, "owner", source, "retry", projectFresh); err == nil {
				t.Fatal("ignored write reported success")
			}
			var scope, id string
			if err := projects.db.QueryRow("SELECT copy_scope,batch_id FROM visual_project_copies WHERE owner_user_id='owner' AND request_id='retry'").Scan(&scope, &id); err != nil || scope != "pending" {
				t.Fatal(scope, err)
			}
			if _, err := projects.db.Exec("DROP TRIGGER ignore_copy"); err != nil {
				t.Fatal(err)
			}
			copied, _, err := copies.Copy(ctx, "owner", source, "retry", projectFresh)
			if err != nil || copied.ID != id {
				t.Fatal(copied.ID, id, err)
			}
			if files := projectAssetIDs(t, copies.Files.DB, id); len(files) != 1 {
				t.Fatal("expected one copied file", files)
			}
			canvas, err := projects.Canvas(ctx, "owner", id)
			if err != nil || !strings.Contains(string(canvas.Nodes), "n1") {
				t.Fatal("missing copied design", err)
			}
		})
	}
}

func TestProjectCopyRechecksAuthorizationWhenReturningAReceipt(t *testing.T) {
	s, _, source, _, _ := copyFixture(t)
	ctx := t.Context()
	if _, _, err := s.Copy(ctx, "owner", source, "denied", nil); err == nil {
		t.Fatal("missing authorization allowed")
	}
	created, _, err := s.Copy(ctx, "owner", source, "replay", projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	revoked := errors.New("access revoked")
	calls := 0
	if value, _, err := s.Copy(ctx, "owner", source, "replay", func(context.Context) error {
		calls++
		if calls > 1 {
			return revoked
		}
		return nil
	}); !errors.Is(err, revoked) || value.ID != "" {
		t.Fatal("stale session saw the project", err)
	}
	retry, _, err := s.Copy(ctx, "owner", source, "replay", projectFresh)
	if err != nil || retry.ID != created.ID {
		t.Fatal("receipt changed", err)
	}
}
