package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func creativeFixture(t *testing.T) (*Projects, *PrevisScenes, string) {
	t.Helper()
	projects, files, _ := fixtureAssets(t)
	created, err := projects.Create(context.Background(), "owner", "creative", project.CreateInput{Title: "创作", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	return projects, &PrevisScenes{Projects: projects, Assets: files}, created.ID
}

func insertSetting(t *testing.T, projects *Projects, projectID, id, kind, title string) {
	t.Helper()
	if _, err := projects.db.Exec(`INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,?,?,'',NULL,0)`, id, projectID, kind, title); err != nil {
		t.Fatal(err)
	}
}

func scriptUpdate(t *testing.T, projects *Projects, projectID string, revision int64, episodes string) (json.RawMessage, error) {
	t.Helper()
	expected := jsonio.Integer64(revision)
	return ScriptWriter{Projects: projects}.UpdateScript(context.Background(), "owner", projectID, project.ScriptUpdateInput{Episodes: json.RawMessage(episodes), Expected: &expected})
}

func dialogueScript(setting, block string) string {
	return `[{"id":"` + uuid.NewString() + `","title":"第一集","scenes":[{"id":"` + uuid.NewString() + `","title":"场景","shots":[{"id":"` + uuid.NewString() + `","title":"镜头","setting_ids":["` + setting + `"],"blocks":[` + block + `]}]}]}]`
}

func TestScriptUpdateNormalizesSettingsAndRevision(t *testing.T) {
	projects, _, projectID := creativeFixture(t)
	setting := uuid.NewString()
	insertSetting(t, projects, projectID, setting, "character", "小明")
	block := `{"id":"` + uuid.NewString() + `","kind":"dialogue","text":"旧名：你好","speaker_setting_id":"` + setting + `","speaker_name":"旧名","mentions":[{"setting_id":"` + setting + `","start":0,"end":2}]}`
	out, err := scriptUpdate(t, projects, projectID, 0, dialogueScript(setting, block))
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Revision int64 `json:"revision"`
		Episodes []struct {
			Scenes []struct {
				Shots []struct {
					Text   string `json:"text"`
					Blocks []struct {
						Text        string `json:"text"`
						SpeakerName string `json:"speaker_name"`
					} `json:"blocks"`
				} `json:"shots"`
			} `json:"scenes"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal(out, &response); err != nil || response.Revision != 1 {
		t.Fatal(response.Revision, err, string(out))
	}
	if response.Episodes[0].Scenes[0].Shots[0].Blocks[0].Text != "小明：你好" || response.Episodes[0].Scenes[0].Shots[0].Blocks[0].SpeakerName != "小明" {
		t.Fatal(string(out))
	}
	if response.Episodes[0].Scenes[0].Shots[0].Text != "小明：你好\n\n" {
		t.Fatal(response.Episodes[0].Scenes[0].Shots[0].Text)
	}
	var stored string
	if err := projects.db.QueryRow(`SELECT episodes FROM visual_scripts WHERE project_id=?`, projectID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var storedEpisodes []map[string]any
	if err := json.Unmarshal([]byte(stored), &storedEpisodes); err != nil {
		t.Fatal(err)
	}
	scene := storedEpisodes[0]["scenes"].([]any)[0].(map[string]any)
	if _, ok := scene["shots"].([]any)[0].(map[string]any)["text"]; ok {
		t.Fatal("derived text stored", stored)
	}
	if !strings.Contains(stored, "小明：你好") {
		t.Fatal(stored)
	}
	if _, err := scriptUpdate(t, projects, projectID, 0, dialogueScript(setting, block)); err == nil {
		t.Fatal("stale script write accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "visual_script_conflict" {
			t.Fatal(err)
		}
	}
	if _, err := scriptUpdate(t, projects, projectID, 1, dialogueScript(setting, block)); err != nil {
		t.Fatal(err)
	}
}

func TestScriptUpdateRejectsUnknownReferences(t *testing.T) {
	projects, _, projectID := creativeFixture(t)
	setting := uuid.NewString()
	insertSetting(t, projects, projectID, setting, "character", "小明")
	missingSetting := strings.Replace(dialogueScript(setting, `{"id":"`+uuid.NewString()+`","kind":"narrative","text":"正文"}`), setting, uuid.NewString(), 1)
	if _, err := scriptUpdate(t, projects, projectID, 0, missingSetting); err == nil {
		t.Fatal("unknown setting accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "visual_setting_reference" {
			t.Fatal(err)
		}
	}
	missingCard := dialogueScript(setting, `{"id":"`+uuid.NewString()+`","kind":"dialogue","text":"无名：内容","speaker_card_id":"`+uuid.NewString()+`"}`)
	if _, err := scriptUpdate(t, projects, projectID, 0, missingCard); err == nil {
		t.Fatal("unknown card accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "visual_script_reference" {
			t.Fatal(err)
		}
	}
}

func TestProjectSettingsCreateAssociateAndUpdate(t *testing.T) {
	projects, _, projectID := creativeFixture(t)
	settings := ProjectSettings{Projects: projects}
	created, err := settings.Create(context.Background(), "owner", projectID, SettingCreateInput{Kind: "character", Title: "小明", Design: "红色外套"})
	if err != nil {
		t.Fatal(err)
	}
	settingID, _ := created["id"].(string)
	expected := int64(0)
	associated, err := settings.Associate(context.Background(), "owner", projectID, settingID, SettingAssociationInput{Expected: &expected, Action: "create", Direction: "card_to_setting"})
	if err != nil {
		t.Fatal(err)
	}
	setting := associated["setting"].(map[string]any)
	cardID, _ := setting["card_id"].(string)
	if cardID == "" || setting["revision"] != int64(1) {
		t.Fatal(associated)
	}
	if associated["card"] == nil {
		t.Fatal("association missing card")
	}
	var rawSettings string
	if err := projects.db.QueryRow(`SELECT project_card_ids FROM visual_canvas_documents WHERE project_id=?`, projectID).Scan(&rawSettings); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rawSettings, cardID) {
		t.Fatal(rawSettings)
	}
	insertSetting(t, projects, projectID, "unused", "scene", "地点")
	block := `{"id":"` + uuid.NewString() + `","kind":"dialogue","text":"小明：你好","speaker_setting_id":"` + settingID + `","speaker_name":"小明"}`
	if _, err := scriptUpdate(t, projects, projectID, 0, dialogueScript(settingID, block)); err != nil {
		t.Fatal(err)
	}
	impact, err := settings.Impact(context.Background(), "owner", projectID, settingID, "")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := impact["confirmation"].(string)
	revision := int64(1)
	if _, err := settings.Update(context.Background(), "owner", projectID, settingID, SettingUpdateInput{Title: "改名", Design: "蓝色", Expected: &revision}); err == nil {
		t.Fatal("update without confirmation accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "visual_setting_confirmation" {
			t.Fatal(err)
		}
	}
	updated, err := settings.Update(context.Background(), "owner", projectID, settingID, SettingUpdateInput{Title: "改名", Design: "蓝色", Expected: &revision, Confirmation: &token})
	if err != nil {
		t.Fatal(err)
	}
	if updated["title"] != "改名" || updated["revision"] != int64(2) {
		t.Fatal(updated)
	}
	var stored string
	if err := projects.db.QueryRow(`SELECT episodes FROM visual_scripts WHERE project_id=?`, projectID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored, "改名：你好") {
		t.Fatal(stored)
	}
}

func TestPrevisSceneCreateUpdateDelete(t *testing.T) {
	_, previs, projectID := creativeFixture(t)
	ctx := context.Background()
	format := 1
	created, err := previs.Create(ctx, "owner", projectID, PrevisSceneInput{Title: "场景一", FormatVersion: &format, Document: json.RawMessage(`{"objects":[]}`)})
	if err != nil {
		t.Fatal(err)
	}
	var scene struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
		Title    string `json:"title"`
	}
	if err := json.Unmarshal(created, &scene); err != nil || scene.Revision != 0 || scene.Title != "场景一" {
		t.Fatal(string(created), err)
	}
	expected := int64(0)
	updated, err := previs.Update(ctx, "owner", projectID, scene.ID, PrevisSceneInput{Title: "场景二", FormatVersion: &format, Document: json.RawMessage(`{"objects":[]}`), Expected: &expected})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(updated, &scene); err != nil || scene.Revision != 1 || scene.Title != "场景二" {
		t.Fatal(string(updated), err)
	}
	if _, err := previs.Update(ctx, "owner", projectID, scene.ID, PrevisSceneInput{Title: "场景三", FormatVersion: &format, Document: json.RawMessage(`{"objects":[]}`), Expected: &expected}); err == nil {
		t.Fatal("stale previs update accepted")
	} else {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "previs_revision_conflict" || len(problem.Current) == 0 {
			t.Fatal(err)
		}
	}
	deleted, err := previs.Delete(ctx, "owner", projectID, scene.ID, 1)
	if err != nil || deleted["deleted"] != true {
		t.Fatal(deleted, err)
	}
	if _, err := previs.Delete(ctx, "owner", projectID, scene.ID, 1); err == nil {
		t.Fatal("missing previs scene delete accepted")
	}
	if _, err := previs.Create(ctx, "owner", projectID, PrevisSceneInput{Title: "外部", FormatVersion: &format, Document: json.RawMessage(`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/x.glb","url":"https://example.com"}}]}`)}); err == nil {
		t.Fatal("external previs asset accepted")
	}
}
