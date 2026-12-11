package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func deletingFixture(t *testing.T) (*CardDeletions, *Projects, *assets.Store, *sql.DB, string, string, string) {
	t.Helper()
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	a := canvasImage(t, files, db, p.ID, "delete-original", false)
	card, e := s.CreateCard(context.Background(), "owner", p.ID, "delete-card", cardInput(t, a), projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	id := dataMap(card)["id"].(string)
	if _, e = s.ArchiveCards(context.Background(), "owner", project.CardArchiveInput{Archived: true, Expected: map[string]jsonio.Integer64{id: 0}}, projectFresh); e != nil {
		t.Fatal(e)
	}
	cleanup := &CardCleanups{Projects: s, Files: files, References: s.References}
	return &CardDeletions{Projects: s, Files: files, Cleanup: cleanup}, s, files, db, p.ID, id, a
}
func deletingInput(t *testing.T, d *CardDeletions, id string, force, files bool) project.CardDeletionInput {
	t.Helper()
	selection := project.CardSelection{Cards: []string{id}, Force: force}
	preview, e := d.Impact(context.Background(), "owner", selection, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	in := project.CardDeletionInput{CardSelection: selection, Request: uuid.NewString(), Preview: []string{id}, Confirmation: preview.Confirmation, Replacements: map[string]string{}, FileRevisions: map[string]int64{}, DeleteFiles: files}
	for _, f := range preview.Files {
		in.FileRevisions[f.ID] = f.Revision
	}
	return in
}
func TestCardDeletionReleasesOwnPinsAndOnlyExplicitlyDeletesFiles(t *testing.T) {
	for _, deleteFiles := range []bool{false, true} {
		t.Run(map[bool]string{false: "keep originals", true: "explicit cleanup"}[deleteFiles], func(t *testing.T) {
			d, s, files, db, _, id, a := deletingFixture(t)
			ctx := context.Background()
			in := deletingInput(t, d, id, false, deleteFiles)
			out, e := d.Delete(ctx, "owner", in, projectFresh)
			if e != nil {
				t.Fatal(e)
			}
			if len(out.DeletedCards) != 1 || out.DeletedCards[0] != id || out.PendingReferences != 0 {
				t.Fatal(out)
			}
			var n int
			if e = s.db.QueryRow(`SELECT count(*) FROM visual_asset_cards WHERE id=?`, id).Scan(&n); e != nil || n != 0 {
				t.Fatal(n, e)
			}
			if e = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card' AND s.resource_id=?`, id).Scan(&n); e != nil || n != 0 {
				t.Fatal("own card pins retained", n, e)
			}
			_, e = files.Describe(ctx, "owner", a)
			if deleteFiles {
				if e == nil || len(out.Files) != 1 || out.Files[0].Status != "deleted" {
					t.Fatal(out, e)
				}
			} else if e != nil || len(out.Files) != 0 {
				t.Fatal(out, e)
			}
			again, e := d.Delete(ctx, "owner", in, projectFresh)
			if e != nil || hashValue(again) != hashValue(out) {
				t.Fatal("lost response duplicated mutation", again, e)
			}
			in.DeleteFiles = !in.DeleteFiles
			if _, e = d.Delete(ctx, "owner", in, projectFresh); e == nil {
				t.Fatal("request ID rebound")
			}
		})
	}
}
func TestCardDeletionStalePreviewForeignUnknownAndLateRevocationRetainEverything(t *testing.T) {
	for _, kind := range []string{"stale card", "stale reference", "foreign", "unknown candidate", "missing candidate", "late authority", "ignored delete", "altered file receipt", "altered reference receipt"} {
		t.Run(kind, func(t *testing.T) {
			d, s, files, _, p, id, a := deletingFixture(t)
			ctx := context.Background()
			in := deletingInput(t, d, id, true, true)
			fresh := projectFresh
			owner := "owner"
			switch kind {
			case "stale card":
				_, _ = s.db.Exec(`UPDATE visual_asset_cards SET revision=revision+1 WHERE id=?`, id)
			case "stale reference":
				_, _ = s.db.Exec(`INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,'character','keep','prose',?,0)`, uuid.NewString(), p, id)
			case "foreign":
				owner = "foreign"
			case "unknown candidate":
				_, e := s.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,status,progress,revision,created_at,updated_at) VALUES('00000000-0000-4000-8000-000000000009','owner',?,'test','image','Test','none','{}','unknown',0,0,'now','now')`, p)
				if e != nil {
					t.Fatal(e)
				}
				_, _ = s.db.Exec(`UPDATE visual_asset_cards SET data=json_set(data,'$.candidate_task_ids',json('["00000000-0000-4000-8000-000000000009"]')) WHERE id=?`, id)
				in = deletingInput(t, d, id, true, true)
			case "missing candidate":
				_, _ = s.db.Exec(`UPDATE visual_asset_cards SET data=json_set(data,'$.candidate_task_ids',json('["00000000-0000-4000-8000-000000000010"]')) WHERE id=?`, id)
				in = deletingInput(t, d, id, true, true)
			case "altered file receipt":
				_, _ = s.db.Exec(`CREATE TRIGGER alter_file AFTER INSERT ON visual_card_cleanup_files BEGIN UPDATE visual_card_cleanup_files SET status='deleted' WHERE request_id=NEW.request_id; END`)
			case "altered reference receipt":
				_, _ = s.db.Exec(`CREATE TRIGGER alter_ref AFTER INSERT ON visual_card_cleanups BEGIN UPDATE visual_card_cleanups SET reference_request_ids='[]' WHERE request_id=NEW.request_id; END`)
			case "late authority":
				calls := 0
				fresh = func(context.Context) error {
					calls++
					if calls >= 4 {
						return errors.New("revoked")
					}
					return nil
				}
			case "ignored delete":
				_, _ = s.db.Exec(`CREATE TRIGGER ignore_card_delete BEFORE DELETE ON visual_asset_cards BEGIN SELECT RAISE(IGNORE);END`)
			}
			if _, e := d.Delete(ctx, owner, in, fresh); e == nil {
				t.Fatal("unsafe deletion admitted")
			}
			var n int
			s.db.QueryRow(`SELECT count(*) FROM visual_asset_cards WHERE id=?`, id).Scan(&n)
			if n != 1 {
				t.Fatal("card changed")
			}
			if _, e := files.Describe(ctx, "owner", a); e != nil {
				t.Fatal("original lost", e)
			}
			s.db.QueryRow(`SELECT count(*) FROM visual_card_cleanups`).Scan(&n)
			if n != 0 {
				t.Fatal("failed source published receipt")
			}
			if kind == "unknown candidate" {
				var status string
				s.db.QueryRow(`SELECT status FROM visual_generation_tasks WHERE id='00000000-0000-4000-8000-000000000009'`).Scan(&status)
				if status != "unknown" {
					t.Fatal("unknown fabricated")
				}
			}
		})
	}
}
func TestForceCardDeletionDetachesTypedLiveReferencesAndPreservesProseHistoryAndFiles(t *testing.T) {
	d, s, files, _, p, id, a := deletingFixture(t)
	ctx := context.Background()
	prose := "保留正文 " + id
	nodes := `[{"id":"node","kind":"image","design_card_id":"` + id + `","design_card_revision":1,"asset_id":"` + a + `","title":"` + prose + `","position":{"x":0,"y":0}},{"id":"video","kind":"video","generation_draft":{"prompt":"` + prose + `","design_references":[{"card_id":"` + id + `","asset_id":"` + a + `"}]},"position":{"x":0,"y":0}}]`
	_, e := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=?,project_card_ids=? WHERE project_id=?`, nodes, `["`+id+`"]`, p)
	if e != nil {
		t.Fatal(e)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,0)`, []any{p, `[{"blocks":[{"speaker_card_id":"` + id + `","text":"` + prose + `","character_bindings":{"角色":"` + id + `"}}]}]`}},
		{`INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,'character','原设定',?,?,0)`, []any{uuid.NewString(), p, prose, id}},
		{`INSERT INTO visual_storyboards(project_id,shots,revision) VALUES(?,?,0)`, []any{p, `[{"id":"shot","card_ids":["` + id + `"],"description":"` + prose + `"}]`}},
		{`INSERT INTO visual_creation_links(project_id,scenes,objects,revision) VALUES(?,?,'[]',0)`, []any{p, `[{"id":"link","card_id":"` + id + `"}]`}},
		{`INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at) VALUES(?,?,'场景',1,?,0,'now','now')`, []any{uuid.NewString(), p, `{"scene_card_id":"` + id + `","text":"` + prose + `","value":9007199254740993,"decimal":1.0}`}},
	} {
		if _, e = s.db.Exec(q.sql, q.args...); e != nil {
			t.Fatal(e)
		}
	}
	in := deletingInput(t, d, id, false, true)
	if _, e = d.Delete(ctx, "owner", in, projectFresh); e == nil {
		t.Fatal("nonforced live reference deleted")
	}
	in = deletingInput(t, d, id, true, true)
	out, e := d.Delete(ctx, "owner", in, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Detached) != 6 || len(out.Files) != 1 || out.Files[0].Status != "skipped" || out.PendingReferences != 0 {
		t.Fatal(out)
	}
	docs, e := cardDeleteDocs(ctx, s.db, "owner")
	if e != nil {
		t.Fatal(e)
	}
	for _, doc := range docs {
		walkCardReferences(doc.Before, "", func(found, path string) {
			if found == id {
				t.Error("live reference retained", path)
			}
		})
	}
	var actual string
	if e = s.db.QueryRow(`SELECT CAST(document AS TEXT) FROM visual_previs_scenes`).Scan(&actual); e != nil || !strings.Contains(actual, "9007199254740993") || !strings.Contains(actual, `1.0`) || !strings.Contains(actual, prose) {
		t.Fatal(actual, e)
	}
	if _, e = files.Describe(ctx, "owner", a); e != nil {
		t.Fatal("used node original removed", e)
	}
}

func TestCardDeletionRetainedFamilyRequiresExplicitSuccessorAndMovesItsPins(t *testing.T) {
	d, s, files, db, p, parent, a := deletingFixture(t)
	ctx := context.Background()
	if _, e := s.ArchiveCards(ctx, "owner", project.CardArchiveInput{Archived: false, Expected: map[string]jsonio.Integer64{parent: 1}}, projectFresh); e != nil {
		t.Fatal(e)
	}
	b := canvasImage(t, files, db, p, "successor-image", false)
	input := cardInput(t, b)
	input.Parent = &parent
	input.ParentAsset = &a
	childRaw, e := s.CreateCard(ctx, "owner", p, "successor", input, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	child := dataMap(childRaw)["id"].(string)
	otherRaw, e := s.CreateCard(ctx, "owner", p, "sibling", input, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	sibling := dataMap(otherRaw)["id"].(string)
	if _, e := s.ArchiveCards(ctx, "owner", project.CardArchiveInput{Archived: true, Expected: map[string]jsonio.Integer64{parent: 2}}, projectFresh); e != nil {
		t.Fatal(e)
	}
	in := deletingInput(t, d, parent, false, true)
	if _, e = d.Delete(ctx, "owner", in, projectFresh); e == nil {
		t.Fatal("missing successor accepted")
	}
	in.Replacements[parent] = parent
	if _, e = d.Delete(ctx, "owner", in, projectFresh); e == nil {
		t.Fatal("invalid successor accepted")
	}
	in.Replacements[parent] = child
	out, e := d.Delete(ctx, "owner", in, projectFresh)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.ChangedCards) != 2 || out.PendingReferences != 0 {
		t.Fatal(out)
	}
	for _, id := range []string{child, sibling} {
		var raw, media string
		var source sql.NullString
		if e = s.db.QueryRow(`SELECT CAST(data AS TEXT),CAST(media_projects AS TEXT),project_id FROM visual_asset_cards WHERE id=?`, id).Scan(&raw, &media, &source); e != nil {
			t.Fatal(e)
		}
		var c map[string]any
		decodeDeletion(raw, &c)
		if source.Valid || (id == child && (c["parent_id"] != nil || c["parent_asset_id"] != nil)) || (id == sibling && (c["parent_id"] != child || c["parent_asset_id"] != b)) {
			t.Fatal(c, source)
		}
		var pins int
		if e = db.QueryRow(`SELECT count(*) FROM asset_reference_pins p JOIN asset_reference_sets s ON s.id=p.reference_set_id WHERE s.resource_kind='card' AND s.resource_id=? AND p.asset_id=?`, id, b).Scan(&pins); e != nil || pins != 1 {
			t.Fatal("retained card pins", id, pins, e)
		}
	}
}
func TestCardDeletionUnknownReferenceOutcomeCommitsOnlyOnceAndRetainsOriginalUntilExplicitRetry(t *testing.T) {
	d, s, files, _, _, id, a := deletingFixture(t)
	ctx := context.Background()
	d.Cleanup.References = cleanupReferences{db: s.db, fail: true}
	in := deletingInput(t, d, id, false, true)
	out, e := d.Delete(ctx, "owner", in, projectFresh)
	if e != nil || out.PendingReferences != 1 || len(out.Files) != 1 || out.Files[0].Status != "pending" {
		t.Fatal(out, e)
	}
	if _, e = files.Describe(ctx, "owner", a); e != nil {
		t.Fatal("unknown outcome removed bytes", e)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM visual_canvas_reference_mutations WHERE owner_user_id='owner' AND state='commit'`).Scan(&n)
	again, e := d.Delete(ctx, "owner", in, projectFresh)
	if e != nil || hashValue(again) != hashValue(out) {
		t.Fatal(again, e)
	}
	var after int
	s.db.QueryRow(`SELECT count(*) FROM visual_canvas_reference_mutations WHERE owner_user_id='owner' AND state='commit'`).Scan(&after)
	if after != n {
		t.Fatal("idempotent call replayed reference prepare")
	}
	d.Cleanup.References = s.References
	out, e = d.Cleanup.Retry(ctx, "owner", in.Request, projectFresh)
	if e != nil || out.PendingReferences != 0 || out.Files[0].Status != "deleted" {
		t.Fatal(out, e)
	}
}
