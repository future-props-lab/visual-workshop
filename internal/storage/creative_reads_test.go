package storage

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func TestCreativeReadsReturnStoredFactsAndEnforceProjectScope(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, err := (project.Service{Repository: s}).Create(ctx, "owner", "read-project", project.CreateInput{Title: "Read facts", Kind: "video"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range []func(context.Context, string, string) (json.RawMessage, error){s.Script, s.Storyboard} {
		raw, err := read(ctx, "owner", p.ID)
		if err != nil || !strings.Contains(string(raw), `"revision":0`) {
			t.Fatal("empty new document contract", err)
		}
		if _, err := read(ctx, "foreign", p.ID); err == nil {
			t.Fatal("foreign project read")
		}
	}
	card := uuid.NewString()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO visual_asset_cards(id,owner_user_id,project_id,revision,data,media_projects) VALUES(?,'owner',?,3,?,'{}')", card, p.ID, `{"kind":"character","title":"Character","design":"Stored design","facts":"retired"}`); err != nil {
		t.Fatal(err)
	}
	setting := uuid.NewString()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,'character','Definition','Stored definition',?,2)", setting, p.ID, card); err != nil {
		t.Fatal(err)
	}
	cards, err := s.Cards(ctx, "owner", "")
	if err != nil || len(cards) != 1 || !strings.Contains(string(cards[0]), "Stored design") || strings.Contains(string(cards[0]), "retired") {
		t.Fatal("card facts/defaults/retirement", err)
	}
	if cards, err := s.Cards(ctx, "foreign", ""); err != nil || len(cards) != 0 {
		t.Fatal("foreign account cards", err)
	}
	if cards, err := s.Cards(ctx, "owner", p.ID); err != nil || len(cards) != 0 {
		t.Fatal("unbound card became project card", err)
	}
	settings, err := s.Settings(ctx, "owner", p.ID)
	if err != nil || len(settings) != 1 || !strings.Contains(string(settings[0]), "Stored definition") {
		t.Fatal("settings facts", err)
	}
	query := project.GenerationQuery{Project: p.ID, Page: 1, PageSize: 100, CurrentNodes: true}
	for _, batches := range []bool{false, true} {
		raw, err := s.Generations(ctx, "owner", query, batches)
		if err != nil || !strings.Contains(string(raw), `"items":[]`) {
			t.Fatal("initial task reads", err)
		}
	}
	if _, err := s.Generations(ctx, "foreign", query, false); err == nil {
		t.Fatal("current nodes leaked foreign project")
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,canvas_node_id,status,progress,error_message,provider_task_id,revision,created_at,updated_at)
	 VALUES('known-task','owner',?,'volcengine_image','image','Synthetic','image','{"prompt":"Stored input"}','node','failed',42,'供应商状态查询暂时失败：timeout','known-provider-task',2,?,?)`, p.ID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	query.CurrentNodes = false
	raw, err := s.Generations(ctx, "owner", query, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Stored input") || !strings.Contains(string(raw), `"can_retry_materialization":true`) || strings.Contains(string(raw), "owner_user_id") {
		t.Fatal("task projection lost facts or exposed private fields")
	}
	// SQLite DATETIME columns are scanned as time.Time. Both list and detail
	// must retain their start time so generation elapsed time survives reloads.
	var list struct {
		Items []struct {
			CreatedAt string `json:"created_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("generation list unreadable: %s (%v)", raw, err)
	}
	if _, err := time.Parse(time.RFC3339Nano, list.Items[0].CreatedAt); err != nil {
		t.Fatalf("generation list lost its start time: %v", err)
	}
	detail, err := s.Generation(ctx, "owner", "known-task", false)
	var task struct {
		CreatedAt string `json:"created_at"`
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(detail, &task); err != nil || task.CreatedAt != list.Items[0].CreatedAt {
		t.Fatalf("generation detail lost its start time: %s (%v)", detail, err)
	}
	query.CurrentNodes = true
	raw, err = s.Generations(ctx, "owner", query, false)
	if err != nil || !strings.Contains(string(raw), `"total":0`) {
		t.Fatal("removed node task incorrectly counted current", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes='[{"id":"node","generation_task_id":"known-task"}]' WHERE project_id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	raw, err = s.Generations(ctx, "owner", query, false)
	if err != nil || !strings.Contains(string(raw), `"total":1`) {
		t.Fatal("saved current node binding lost", err)
	}
}
