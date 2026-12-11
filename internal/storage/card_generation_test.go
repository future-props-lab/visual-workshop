package storage

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"github.com/google/uuid"
)

type cardGenerationIntake struct {
	calls int
	task  json.RawMessage
}

func (f *cardGenerationIntake) Create(ctx context.Context, subject generationrun.Subject, id, project string, raw json.RawMessage, batch *generation.Batch) (generation.Admission, error) {
	f.calls++
	f.task = raw
	return generation.Admission{Records: []dispatch.Record{{TaskID: "task-card"}}, Result: json.RawMessage(`{"id":"task-card"}`)}, nil
}

type cardGenerationScheduler struct{}

func (cardGenerationScheduler) Ready(context.Context) error { return nil }
func (cardGenerationScheduler) Enqueue(generationrun.Subject, generation.Admission) (int, error) {
	return 0, nil
}

func TestCardGenerationCandidatesTaskAndReplays(t *testing.T) {
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	asset := canvasImage(t, files, db, p.ID, "card-generation-image", false)
	raw, err := s.CreateCard(ctx, "owner", p.ID, "card-generation", cardInput(t, asset), func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	card := dataMap(raw)["id"].(string)
	intake := &cardGenerationIntake{}
	generations := CardGenerations{Projects: s, Intake: intake, Scheduler: cardGenerationScheduler{}}
	input := CardGenerationInput{RequestID: uuid.NewString(), Expected: 0, ModelID: "model", Prompt: "  提示  "}
	if _, err := generations.Generate(ctx, generationrun.Subject{Owner: "owner"}, p.ID, card, input); err != nil {
		t.Fatal(err)
	}
	var task json.RawMessage = intake.task
	var arguments map[string]any
	if err := json.Unmarshal(task, &arguments); err != nil {
		t.Fatal(err)
	}
	if _, sentSize := arguments["size"]; sentSize {
		t.Fatalf("unexpected size on a prompt-only image task: %v", arguments)
	}
	if arguments["prompt"] != "提示" || arguments["model_id"] != "model" || arguments["kind"] != "image" {
		t.Fatal(arguments)
	}
	var revision int
	var data string
	if err := s.db.QueryRow(`SELECT revision,data FROM visual_asset_cards WHERE id=?`, card).Scan(&revision, &data); err != nil || revision != 1 || !containsTask(data) {
		t.Fatal(revision, data, err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,input_revision,status,progress,revision,created_at,updated_at) VALUES('task-card','owner',?,'volcengine_image','image','p','m','{}','{}','queued',0,0,?,?)`, p.ID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	replay, err := generations.Generate(ctx, generationrun.Subject{Owner: "owner"}, p.ID, card, input)
	if err != nil {
		t.Fatal(err)
	}
	if intake.calls != 1 || len(replay) == 0 {
		t.Fatal(intake.calls, string(replay))
	}
	stale := CardGenerationInput{RequestID: uuid.NewString(), Expected: 0, ModelID: "model", Prompt: "again", Size: "1024x1024"}
	if _, err := generations.Generate(ctx, generationrun.Subject{Owner: "owner"}, p.ID, card, stale); err == nil || faultCode(err) != "visual_card_conflict" {
		t.Fatal(err)
	}
}

func containsTask(raw string) bool {
	var data struct {
		Tasks []string `json:"candidate_task_ids"`
	}
	if json.Unmarshal([]byte(raw), &data) != nil {
		return false
	}
	for _, id := range data.Tasks {
		if id == "task-card" {
			return true
		}
	}
	return false
}
