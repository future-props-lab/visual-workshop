package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func requireCardFault(t *testing.T, err error, code string) {
	t.Helper()
	var p *fault.Error
	if !errors.As(err, &p) || p.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestLibraryCardConfirmationAndLinkedScriptAtomicity(t *testing.T) {
	ctx := t.Context()
	s, _, filesDB := fixtureAssets(t)
	p := createCanvasProject(t, s)
	settings := ProjectSettings{Projects: s}
	setting := uuid.NewString()
	insertSetting(t, s, p.ID, setting, "character", "小明")
	zero := int64(0)
	associated, err := settings.Associate(ctx, "owner", p.ID, setting, SettingAssociationInput{Expected: &zero, Action: "create", Direction: "card_to_setting"})
	if err != nil {
		t.Fatal(err)
	}
	id := associated["setting"].(map[string]any)["card_id"].(string)
	block := `{"id":"` + uuid.NewString() + `","kind":"dialogue","text":"小明：你好","speaker_setting_id":"` + setting + `","speaker_name":"小明"}`
	if _, err = scriptUpdate(t, s, p.ID, 0, dialogueScript(setting, block)); err != nil {
		t.Fatal(err)
	}
	input, err := project.DecodeLibraryCardUpdate(json.RawMessage(`{"kind":"character","title":"小红","design":"更新","expected_revision":0}`))
	if err != nil {
		t.Fatal(err)
	}
	edit := func(request string, fresh func(context.Context) error) error {
		_, err := s.PutLibraryCard(ctx, "owner", id, request, input, fresh)
		return err
	}
	token := func() *string {
		impact, e := settings.CardImpact(ctx, "owner", id)
		if e != nil {
			t.Fatal(e)
		}
		confirm := impact["confirmation"].(string)
		return &confirm
	}
	requireCardFault(t, edit("unconfirmed", projectFresh), "visual_setting_confirmation")
	input.Confirmation = token()
	other, err := s.Create(ctx, "owner", "other-project", project.CreateInput{Title: "另一项目", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	otherID := uuid.NewString()
	insertSetting(t, s, other.ID, otherID, "character", "小明")
	impact, err := settings.Impact(ctx, "owner", other.ID, otherID, id)
	if err != nil {
		t.Fatal(err)
	}
	link := impact["confirmation"].(string)
	if _, err = settings.Associate(ctx, "owner", other.ID, otherID, SettingAssociationInput{Expected: &zero, Action: "link", Direction: "card_to_setting", CardID: &id, Confirmation: &link}); err != nil {
		t.Fatal(err)
	}
	requireCardFault(t, edit("outdated", projectFresh), "visual_setting_confirmation")
	input.Confirmation = token()
	calls := 0
	err = edit("stale-between-checks", func(context.Context) error {
		calls++
		if calls == 2 {
			_, e := s.db.Exec(`UPDATE visual_project_settings SET revision=revision+1 WHERE id=?`, otherID)
			return e
		}
		return nil
	})
	requireCardFault(t, err, "visual_setting_confirmation")
	input.Confirmation = token()
	for _, table := range []string{"visual_project_settings", "visual_scripts"} {
		if _, err = s.db.Exec("CREATE TRIGGER ignored BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
			t.Fatal(err)
		}
		if err = edit("ignored-"+table, projectFresh); err == nil {
			t.Fatal("silent partial sync", table)
		}
		if _, err = s.db.Exec("DROP TRIGGER ignored"); err != nil {
			t.Fatal(err)
		}
	}
	calls = 0
	revoked := errors.New("revoked")
	err = edit("revoked", func(context.Context) error {
		calls++
		if calls == 3 {
			return revoked
		}
		return nil
	})
	if !errors.Is(err, revoked) {
		t.Fatal("missing precommit refresh", calls, err)
	}
	check := func(name string, revision int64) {
		t.Helper()
		card, e := settings.loadCard(ctx, s.db, "owner", id)
		if e != nil || card.Revision != revision || card.Data["title"] != name {
			t.Fatal(card, e)
		}
		for projectID, settingID := range map[string]string{p.ID: setting, other.ID: otherID} {
			row, e := settings.loadSetting(ctx, s.db, "owner", projectID, settingID)
			if e != nil || row.Title != name {
				t.Fatal(row, e)
			}
		}
		raw, rev, e := scriptRow(ctx, s.db, p.ID)
		if e != nil || rev != revision+1 || !strings.Contains(string(raw), name) {
			t.Fatal(string(raw), rev, e)
		}
		if revision > 0 {
			var pinned int64
			if e = filesDB.QueryRow("SELECT resource_revision FROM asset_reference_sets WHERE resource_kind='card' AND resource_id=?", id).Scan(&pinned); e != nil || pinned != revision {
				t.Fatal(pinned, e)
			}
		}
	}
	check("小明", 0)
	if err = edit("ok", projectFresh); err != nil {
		t.Fatal(err)
	}
	check("小红", 1)
	input.Expected = 1
	input.Data.Title = "小晴"
	input.Confirmation = token()
	if err = edit("again", projectFresh); err != nil {
		t.Fatal(err)
	}
	check("小晴", 2)
}

func TestLibraryCardRetainsCandidatesAndRecognizesImportedOriginal(t *testing.T) {
	ctx := t.Context()
	links, files, p, body := assetLinksFixture(t)
	original, err := files.UploadProject(ctx, "owner", p, projectInput(body, "card-original"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	s := files.Projects
	raw, err := s.CreateCard(ctx, "owner", p, "make-card", cardInput(t, original.ID), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	id := dataMap(raw)["id"].(string)
	copies, err := links.ImportToLibrary(ctx, "owner", "copy-card", LibraryImportInput{SourceProjectID: p, AssetIDs: []string{original.ID}}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	copyID := copies[0].ID
	input := project.CardImageUpdate{Data: cardInput(t, copyID)}
	raw, err = s.PutLibraryCard(ctx, "owner", id, "copy", input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), original.ID) || dataMap(raw)["adopted_asset_id"] != copyID {
		t.Fatal("copied project image reappeared", string(raw))
	}
	another := canvasImage(t, files.Originals, files.DB, p, "different", false)
	input = project.CardImageUpdate{Expected: 1, Data: cardInput(t, another)}
	raw, err = s.PutLibraryCard(ctx, "owner", id, "different", input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	candidates := stringSlice(dataMap(raw)["candidate_asset_ids"])
	if fmt.Sprint(candidates) != fmt.Sprint([]string{another, copyID}) {
		t.Fatal("lost adopted history", candidates)
	}
	input.Expected = 2
	input.Data.Voice = &another
	_, err = s.PutLibraryCard(ctx, "owner", id, "bad-voice", input, projectFresh)
	requireCardFault(t, err, "visual_asset_scope")
	_, err = s.PutLibraryCard(ctx, "foreign", id, "foreign-card", input, projectFresh)
	requireCardFault(t, err, "not_found")
}

func TestLibraryCardRejectsForgedSourcesTasksAndMissingNonEmptyLedger(t *testing.T) {
	ctx := t.Context()
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	asset := canvasImage(t, files, db, p.ID, "legacy", false)
	data := cardInput(t, asset)
	data.Source = &project.ScriptReference{SceneID: uuid.NewString()}
	_, err := s.CreateCard(ctx, "owner", "", "forged", data, projectFresh)
	requireCardFault(t, err, "visual_card_source")
	data.Source = nil
	id := uuid.NewString()
	body, _ := json.Marshal(data)
	if _, err = s.db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,revision,data,media_projects) VALUES(?,'owner',0,?,'{}')`, id, string(body)); err != nil {
		t.Fatal(err)
	}
	input := project.CardImageUpdate{Data: data}
	_, err = s.PutLibraryCard(ctx, "owner", id, "missing", input, projectFresh)
	requireCardFault(t, err, "reference_projection_required")
	input.Data.CandidateTasks = []string{uuid.NewString()}
	_, err = s.PutLibraryCard(ctx, "owner", id, "illegal-task", input, projectFresh)
	requireCardFault(t, err, "visual_card_update_scope")
}
