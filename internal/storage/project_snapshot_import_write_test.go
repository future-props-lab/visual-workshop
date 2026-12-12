package storage

import (
	"errors"
	"os"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/google/uuid"
)

func snapshotWriteFixture(t *testing.T, target string) (*ProjectSnapshots, *os.File, string) {
	t.Helper()
	snapshots, projects, _, source, _ := snapshotFixture(t)
	seed := func(query string, args ...any) {
		t.Helper()
		if _, err := projects.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed(`INSERT INTO visual_storyboards(project_id,shots,revision) VALUES(?,'[]',0)`, source)
	if target == "previs_scenes" {
		seed(`INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at) VALUES(?,?,'Scene',1,'{"version":1,"objects":[],"gridVisible":true,"view":{"position":{},"target":{}}}',0,?,?)`, uuid.NewString(), source, stamp(), stamp())
	}
	seed(`INSERT INTO visual_node_acceptance_bindings(id,owner_user_id,project_id,node_id,scheme_id,revision) VALUES(?,'owner',?,'text',NULL,0)`, uuid.NewString(), source)
	// Omit dependents where a foreign key would otherwise mask the ignored write.
	if target != "node_outputs" && target != "acceptance_standard_versions" {
		run := uuid.NewString()
		seed(`INSERT INTO visual_acceptance_runs(id,owner_user_id,project_id,node_id,output_id,standard_id,request_id,fingerprint,scheme_id,execution_result,status,decision,snapshot,results,evidence,decisions,revision,created_at,updated_at)
			SELECT ?,'owner',o.project_id,o.node_id,o.id,v.id,?,'snapshot','legacy','{}','completed','historical',v.document,'[]','[]','[]',0,?,?
			FROM visual_node_outputs o JOIN visual_acceptance_standard_versions v ON v.project_id=o.project_id WHERE o.project_id=?`, run, uuid.NewString(), stamp(), stamp(), source)
		if target != "acceptance_runs" {
			seed(`INSERT INTO visual_acceptance_repair_drafts(id,owner_user_id,project_id,run_id,text,revision) VALUES(?,'owner',?,?,'Retry',0)`, uuid.NewString(), source, run)
		}
	}
	file, _, err := snapshots.Export(t.Context(), "owner", source, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { projectarchive.Discard(file) })
	return snapshots, file, source
}

func TestSnapshotImportRequiresBusinessRows(t *testing.T) {
	for _, target := range []string{
		"canvas_documents", "node_outputs", "project_settings", "scripts", "storyboards", "previs_scenes",
		"node_acceptance_bindings", "acceptance_standards", "acceptance_standard_versions", "acceptance_runs", "acceptance_repair_drafts",
		"standard_asset", "run_asset",
	} {
		t.Run(target, func(t *testing.T) {
			snapshots, file, source := snapshotWriteFixture(t, target)
			db := snapshots.Projects.db
			ctx := t.Context()
			_, sha, err := projectarchive.OpenFile(ctx, file, "visual-workshop")
			if err != nil {
				t.Fatal(err)
			}
			scope := operations.Scope{Owner: "owner", Kind: "visual", Resource: "snapshot-import", Request: digest("visual-snapshot-import:" + sha), Fingerprint: sha}
			table, event, condition := "visual_"+target, "INSERT", ""
			status := 503
			switch target {
			case "canvas_documents":
				event = "UPDATE OF nodes"
				status = 409
			case "standard_asset", "run_asset":
				table = "visual_acceptance_asset_references"
				parent := "visual_acceptance_standard_versions"
				if target == "run_asset" {
					parent = "visual_acceptance_runs"
				}
				condition = " WHEN EXISTS(SELECT 1 FROM " + parent + " WHERE id=NEW.owner_id)"
			}
			if _, err := db.Exec("CREATE TRIGGER ignore_snapshot BEFORE " + event + " ON " + table + condition + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			var failure *fault.Error
			if value, _, err := snapshots.Import(ctx, "owner", file, projectFresh); !errors.As(err, &failure) || failure.Status != status || value.ID != "" {
				t.Fatalf("incomplete import must fail with %d and no project: %v", status, err)
			}
			if _, found, err := operations.Lookup(ctx, db, scope); err != nil || found {
				t.Fatal("incomplete import published a receipt", err)
			}
			var visible int
			if err := db.QueryRow(`SELECT
				(SELECT count(*) FROM visual_canvas_documents WHERE project_id<>? AND nodes<>'[]') +
				(SELECT count(*) FROM visual_node_outputs WHERE project_id<>?)`, source, source).Scan(&visible); err != nil || visible != 0 {
				t.Fatal("canvas and outputs were not rolled back", visible, err)
			}
			if _, err := db.Exec("DROP TRIGGER ignore_snapshot"); err != nil {
				t.Fatal(err)
			}
			saved, _, err := snapshots.Import(ctx, "owner", file, projectFresh)
			if err != nil || saved.ID == "" || saved.ID == source {
				t.Fatal("retry failed", err)
			}
			if _, found, err := operations.Lookup(ctx, db, scope); err != nil || !found {
				t.Fatal("retry missing receipt", err)
			}
			var n int
			if err := db.QueryRow("SELECT count(*) FROM "+table+" WHERE project_id=?", saved.ID).Scan(&n); err != nil || n == 0 || (table == "visual_acceptance_asset_references" && n != 2) {
				t.Fatal("retry missing rows", n, err)
			}
			replay, _, err := snapshots.Import(ctx, "owner", file, projectFresh)
			if err != nil || replay.ID != saved.ID {
				t.Fatal("retry duplicated project", err)
			}
		})
	}
}

func TestSnapshotImportAcceptanceAssetRequiresSameProject(t *testing.T) {
	for _, crossProject := range []bool{false, true} {
		snapshots, file, _ := snapshotWriteFixture(t, "")
		project := "NEW.project_id"
		if crossProject {
			project = "(SELECT id FROM visual_workshop_projects WHERE id<>NEW.project_id LIMIT 1)"
		}
		if _, err := snapshots.Projects.db.Exec(`CREATE TRIGGER seed_reference AFTER INSERT ON visual_acceptance_standard_versions BEGIN
			INSERT INTO visual_acceptance_asset_references(owner_id,asset_id,project_id) VALUES(NEW.id,json_extract(NEW.document,'$.criteria[0].reference_asset_ids[0]'),` + project + `); END`); err != nil {
			t.Fatal(err)
		}
		value, _, err := snapshots.Import(t.Context(), "owner", file, projectFresh)
		var failure *fault.Error
		if crossProject && (!errors.As(err, &failure) || failure.Status != 503 || value.ID != "") {
			t.Fatal("accepted a reference owned by a different project")
		}
		if !crossProject && (err != nil || value.ID == "") {
			t.Fatal("rejected a matching reference", err)
		}
	}
}
