package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func deleteChoice(p project.DeletionImpact) project.DeletionInput {
	return project.DeletionInput{Confirmation: p.Confirmation, DeleteCards: []string{}, Replacements: map[string]string{}}
}
func TestNativeProjectDeletionRemovesPrivateFilesAndRetriesOriginalDecision(t *testing.T) {
	f, id, data := projectFilesFixture(t)
	ctx := context.Background()
	u := NodeUploads{Files: f, Projects: f.Projects}
	canvas, e := u.Material(ctx, "owner", id, materialInput(data), projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	var nodes []map[string]any
	json.Unmarshal(canvas.Nodes, &nodes)
	asset := nodes[0]["asset_id"].(string)
	s := ProjectDeletion{Projects: f.Projects, Files: f.Originals}
	impact, e := s.Impact(ctx, "owner", id)
	if e != nil {
		t.Fatal(e)
	}
	if len(impact.Cards) != 0 {
		t.Fatal(impact)
	}
	if _, e = s.Impact(ctx, "foreign", id); e == nil {
		t.Fatal("foreign deletion preview")
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e != nil {
		t.Fatal(e)
	}
	if _, e = f.Projects.Get(ctx, "owner", id); e == nil {
		t.Fatal("project retained")
	}
	if _, e = f.Originals.Describe(ctx, "owner", asset); e == nil {
		t.Fatal("private file retained")
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e != nil {
		t.Fatal("lost response replay", e)
	}
	var n int
	f.DB.QueryRow(`SELECT count(*) FROM asset_file_deletions`).Scan(&n)
	if n != 1 {
		t.Fatal("cleanup not journaled exactly once", n)
	}
	if _, e = f.Projects.Create(ctx, "owner", "unrelated", project.CreateInput{Title: "Unrelated", Kind: "canvas"}, projectFresh); e != nil {
		t.Fatal(e)
	}
}
func insertDeletionCard(t *testing.T, db *sql.DB, id, projectID, asset, parent string) {
	t.Helper()
	data := map[string]any{"kind": "character", "title": id, "adopted_asset_id": asset, "archived": false, "candidate_task_ids": []string{}}
	if parent != "" {
		data["parent_id"] = parent
		data["parent_asset_id"] = asset
	}
	raw, _ := json.Marshal(data)
	media, _ := json.Marshal(map[string]string{asset: projectID})
	_, e := db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,'owner',?,0,?,?)`, id, projectID, string(raw), string(media))
	if e != nil {
		t.Fatal(e)
	}
}
func TestNativeProjectDeletionRetainsCardsAndOriginalAndDoesNotRewriteUnrelatedCards(t *testing.T) {
	f, id, data := projectFilesFixture(t)
	ctx := context.Background()
	u := NodeUploads{Files: f, Projects: f.Projects}
	canvas, e := u.Material(ctx, "owner", id, materialInput(data), projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	var nodes []map[string]any
	json.Unmarshal(canvas.Nodes, &nodes)
	asset := nodes[0]["asset_id"].(string)
	insertDeletionCard(t, f.Projects.db, "card", id, asset, "")
	peer, e := f.Projects.Create(ctx, "owner", "other", project.CreateInput{Title: "Peer", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	insertDeletionCard(t, f.Projects.db, "unrelated", peer.ID, asset, "")
	// It is another project's card, but its original is from the deleted project;
	// both cards must retain that exact original and detach only its placement.
	_, e = f.Projects.db.Exec(`UPDATE visual_asset_cards SET media_projects='{}' WHERE id='unrelated'`)
	if e != nil {
		t.Fatal(e)
	}
	s := ProjectDeletion{Projects: f.Projects, Files: f.Originals}
	impact, e := s.Impact(ctx, "owner", id)
	if e != nil {
		t.Fatal(e)
	}
	if len(impact.Cards) != 1 || !impact.Cards[0].Originals[0].Available {
		t.Fatal("missing card/original", impact)
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e != nil {
		t.Fatal(e)
	}
	a, e := f.Originals.Describe(ctx, "owner", asset)
	if e != nil || a.ProjectID.Valid {
		t.Fatal("original was lost instead of transferred", e)
	}
	fd, _, e := f.Originals.Content(ctx, "owner", asset)
	if e != nil {
		t.Fatal("retained original unreadable", e)
	}
	actual, e := io.ReadAll(fd)
	fd.Close()
	if e != nil || !bytes.Equal(actual, data) {
		t.Fatal("retained original bytes changed", e)
	}
	if _, e = f.Originals.CleanupOnce(ctx, 100); e != nil {
		t.Fatal(e)
	}
	fd, _, e = f.Originals.Content(ctx, "owner", asset)
	if e != nil {
		t.Fatal("cleanup removed retained original", e)
	}
	fd.Close()
	var source sql.NullString
	var revision int
	var media string
	if e = f.Projects.db.QueryRow(`SELECT project_id,revision,media_projects FROM visual_asset_cards WHERE id='card'`).Scan(&source, &revision, &media); e != nil || source.Valid || revision != 1 {
		t.Fatal("card not detached", e)
	}
	if e = f.Projects.db.QueryRow(`SELECT revision FROM visual_asset_cards WHERE id='unrelated'`).Scan(&revision); e != nil || revision != 0 {
		t.Fatal("unrelated card rewritten", revision, e)
	}
}
func TestNativeProjectDeletionRejectsStalePreviewAndPreservesForeignFolders(t *testing.T) {
	f, id, _ := projectFilesFixture(t)
	ctx := context.Background()
	s := ProjectDeletion{Projects: f.Projects, Files: f.Originals}
	impact, e := s.Impact(ctx, "owner", id)
	if e != nil {
		t.Fatal(e)
	}
	title := "changed"
	revision := jsonio.Integer64(0)
	if _, e = f.Projects.Patch(ctx, "owner", id, project.PatchInput{Expected: &revision, Title: &title}, projectFresh); e != nil {
		t.Fatal(e)
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e == nil {
		t.Fatal("stale preview deleted current project")
	}
	if _, e = f.Projects.Get(ctx, "owner", id); e != nil {
		t.Fatal(e)
	}
	if _, e = f.DB.Exec(`INSERT INTO visual_asset_folders(id,owner_user_id,project_id,name,revision,created_at,updated_at) VALUES('folder','owner',?,'Folder',0,'now','now')`, id); e != nil {
		t.Fatal(e)
	}
	// A cross-scope descendant must make Assets cleanup fail atomically.
	if _, e = f.DB.Exec(`INSERT INTO visual_asset_folders(id,owner_user_id,parent_id,name,revision,created_at,updated_at) VALUES('foreign-folder','foreign','folder','Foreign',0,'now','now')`); e != nil {
		t.Fatal(e)
	}
	impact, e = s.Impact(ctx, "owner", id)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e == nil {
		t.Fatal("cross-scope folder cleanup accepted")
	}
	var n int
	f.DB.QueryRow(`SELECT count(*) FROM visual_asset_folders WHERE id='foreign-folder'`).Scan(&n)
	if n != 1 {
		t.Fatal("foreign data deleted")
	}
	// The committed business decision is retained so safe cleanup can be retried.
	f.Projects.db.QueryRow(`SELECT count(*) FROM visual_native_project_removals WHERE project_id=? AND state='committed'`, id).Scan(&n)
	if n != 1 {
		t.Fatal("pending decision lost")
	}
	if _, e = f.DB.Exec(`DELETE FROM visual_asset_folders WHERE id='foreign-folder'`); e != nil {
		t.Fatal(e)
	}
	if e = s.Recover(ctx); e != nil {
		t.Fatal("committed decision not recovered", e)
	}
	if e = s.Delete(ctx, "owner", id, impact.Revision, deleteChoice(impact), projectFresh); e != nil {
		t.Fatal(e)
	}
}

func TestNativeProjectDeletionFencesUnknownTasksUploadsAndIgnoredDelete(t *testing.T) {
	for _, kind := range []string{"unknown-task", "upload", "ignored-delete"} {
		t.Run(kind, func(t *testing.T) {
			f, id, _ := projectFilesFixture(t)
			ctx := context.Background()
			s := ProjectDeletion{Projects: f.Projects, Files: f.Originals}
			switch kind {
			case "unknown-task":
				_, e := f.Projects.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,status,progress,revision,created_at,updated_at) VALUES('unknown','owner',?,'test','image','Test','test','{}','unknown',0,0,'now','now')`, id)
				if e != nil {
					t.Fatal(e)
				}
			case "upload":
				_, _, e := f.claimUpload(ctx, projectUploadScope{Owner: "owner", Project: id, RequestID: "unknown-upload", Filename: "unknown.png", MIME: "image/png", Kind: "image", Name: "unknown", Bytes: 1, SHA256: hashValue("one")})
				if e != nil {
					t.Fatal(e)
				}
			case "ignored-delete":
				_, e := f.Projects.db.Exec(`CREATE TRIGGER ignore_project_delete BEFORE DELETE ON visual_workshop_projects BEGIN SELECT RAISE(IGNORE); END`)
				if e != nil {
					t.Fatal(e)
				}
			}
			p, e := s.Impact(ctx, "owner", id)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.Delete(ctx, "owner", id, p.Revision, deleteChoice(p), projectFresh); e == nil {
				t.Fatal("unconfirmed work/project deletion acknowledged")
			}
			if _, e = f.Projects.Get(ctx, "owner", id); e != nil {
				t.Fatal("project lost", e)
			}
			var n int
			if e = f.Projects.db.QueryRow(`SELECT count(*) FROM visual_native_project_removals`).Scan(&n); e != nil || n != 0 {
				t.Fatal("false committed receipt", n, e)
			}
		})
	}
}

func TestNativeProjectDeletionKeepsSharedCardAndRequiresSuccessor(t *testing.T) {
	f, id, data := projectFilesFixture(t)
	ctx := context.Background()
	c, e := (&NodeUploads{Files: f, Projects: f.Projects}).Material(ctx, "owner", id, materialInput(data), projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	var nodes []map[string]any
	json.Unmarshal(c.Nodes, &nodes)
	a := nodes[0]["asset_id"].(string)
	insertDeletionCard(t, f.Projects.db, "main", id, a, "")
	insertDeletionCard(t, f.Projects.db, "child", id, a, "main")
	peer, e := f.Projects.Create(ctx, "owner", "shared-peer", project.CreateInput{Title: "Peer", Kind: "canvas"}, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Projects.db.Exec(`UPDATE visual_canvas_documents SET project_card_ids='["child"]' WHERE project_id=?`, peer.ID); e != nil {
		t.Fatal(e)
	}
	s := ProjectDeletion{Projects: f.Projects, Files: f.Originals}
	p, e := s.Impact(ctx, "owner", id)
	if e != nil {
		t.Fatal(e)
	}
	bad := deleteChoice(p)
	bad.DeleteCards = []string{"child"}
	if e = s.Delete(ctx, "owner", id, p.Revision, bad, projectFresh); e == nil {
		t.Fatal("shared card deleted")
	}
	choice := deleteChoice(p)
	choice.DeleteCards = []string{"main"}
	if e = s.Delete(ctx, "owner", id, p.Revision, choice, projectFresh); e == nil {
		t.Fatal("missing main-card successor accepted")
	}
	choice.Replacements = map[string]string{"main": "child"}
	if e = s.Delete(ctx, "owner", id, p.Revision, choice, projectFresh); e != nil {
		t.Fatal(e)
	}
	var raw string
	if e = f.Projects.db.QueryRow(`SELECT data FROM visual_asset_cards WHERE id='child'`).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	var card map[string]any
	json.Unmarshal([]byte(raw), &card)
	if card["parent_id"] != nil || card["parent_asset_id"] != nil {
		t.Fatal("replacement family not normalized")
	}
	fd, _, e := f.Originals.Content(ctx, "owner", a)
	if e != nil {
		t.Fatal(e)
	}
	fd.Close()
}
