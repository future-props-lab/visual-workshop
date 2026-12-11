package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
)

func intakeActor(t *testing.T, session string) apphost.BackgroundJobAuthorization {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"version": 1, "application": "dsh-visual-workshop", "kind": "browser", "identity": apphost.JobAuthorization{AccountID: "owner", OwnerID: "owner", Role: "user", SessionID: session}})
	actor, err := apphost.RestoreBackgroundJobAuthorization(raw)
	if err != nil {
		t.Fatal(err)
	}
	return actor
}
func intakePlan(t *testing.T, s *Projects, projectID string, count int, target bool, seed bool) generation.Plan {
	t.Helper()
	fields := map[string]any{"kind": "image", "model_id": "model", "prompt": "Synthetic intake"}
	if seed {
		fields["seed"] = json.Number("9007199254740993")
	}
	if target {
		fields["canvas_node_id"] = "target"
		fields["expected_canvas_revision"] = 0
	}
	raw, _ := json.Marshal(fields)
	request, err := generationinput.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.PrepareGenerationSnapshot(context.Background(), "owner", projectID, raw, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := generation.Build(projectID, protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "volcengine_image", ProviderName: "Provider", ModelSlug: "model", ReferenceRules: protocol.GenerationReferenceRules{FrameConstraints: true}}, request, snap, count)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}
func intakeFixture(t *testing.T, count int, target bool) (*Projects, *GenerationIntakes, generation.Plan, *generation.Batch) {
	t.Helper()
	s := fixture(t)
	p := createCanvasProject(t, s)
	if target {
		if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=? WHERE project_id=?`, `[{"id":"target","kind":"image","title":"图片","position":{"x":0,"y":0}}]`, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	var batch *generation.Batch
	if count > 1 {
		batch = &generation.Batch{GridSize: count, GridOutput: "nodes"}
	}
	return s, repo, intakePlan(t, s, p.ID, count, target, true), batch
}
func intakeFresh(context.Context) error { return nil }
func countIntake(t *testing.T, s *Projects, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func TestNativeGenerationStartReplayKeepsOriginalPlanAndActor(t *testing.T) {
	s, repo, plan, batch := intakeFixture(t, 4, false)
	actor := intakeActor(t, "original-session")
	first, created, err := repo.Start(context.Background(), "request", plan, actor, batch, intakeFresh)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	otherPlan := intakePlan(t, s, plan.Project(), 4, false, true)
	again, created, err := repo.Start(context.Background(), "request", otherPlan, intakeActor(t, "new-session"), batch, intakeFresh)
	if err != nil || created || again.Plan.ID() != first.Plan.ID() {
		t.Fatal("replay changed plan", created, err)
	}
	a, _ := first.Actor.PrivateJSON()
	b, _ := again.Actor.PrivateJSON()
	if string(a) != string(b) {
		t.Fatal("replay changed original actor")
	}
	if _, err := repo.Get(context.Background(), "other", "request"); err == nil {
		t.Fatal("foreign read")
	}
	if countIntake(t, s, "visual_generation_tasks") != 0 || countIntake(t, s, "dispatch") != 0 {
		t.Fatal("Start dispatched work")
	}
	if _, err := json.Marshal(first); err == nil {
		t.Fatal("private intake exposed")
	}
	changed := *batch
	changed.GridOutput = "composite"
	if _, _, err := repo.Start(context.Background(), "request", otherPlan, actor, &changed, intakeFresh); err == nil {
		t.Fatal("changed frozen batch")
	}
	if _, err := repo.Get(context.Background(), "owner", "request"); err != nil {
		t.Fatal(err)
	}
}
func TestNativeGenerationCommitAtomicSingleFourNineAndReadOnlyReplay(t *testing.T) {
	for _, count := range []int{1, 4, 9} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, repo, plan, batch := intakeFixture(t, count, true)
			if _, _, err := repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh); err != nil {
				t.Fatal(err)
			}
			cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
			if err != nil {
				t.Fatal(err)
			}
			out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, cap, intakeFresh)
			if err != nil || len(out.Permits) != count || len(out.Records) != count || !json.Valid(out.Result) {
				t.Fatal("commit", err, len(out.Permits), len(out.Records), string(out.Result))
			}
			if countIntake(t, s, "visual_generation_tasks") != count || countIntake(t, s, "dispatch") != count || countIntake(t, s, "visual_generation_dispatches") != count {
				t.Fatal("partial batch")
			}
			tasks, _ := plan.Tasks()
			for _, task := range tasks {
				var payload, revision string
				if err := s.db.QueryRow(`SELECT request_payload,input_revision FROM visual_generation_tasks WHERE id=?`, task.ID).Scan(&payload, &revision); err != nil || !strings.Contains(payload, "9007199254740993") && count == 1 {
					t.Fatal("lost exact seed", payload, err)
				}
				if !strings.Contains(revision, `"submitted_prompt":"Synthetic intake"`) {
					t.Fatal("provenance lost")
				}
			}
			canvas, err := s.Canvas(context.Background(), "owner", plan.Project())
			if err != nil || canvas.Revision != 1 {
				t.Fatal(canvas.Revision, err)
			}
			var nodes []map[string]any
			json.Unmarshal(canvas.Nodes, &nodes)
			if len(nodes) != count {
				t.Fatal("task bindings missing", len(nodes))
			}
			again, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, nil, intakeFresh)
			if err != nil || len(again.Permits) != 0 || len(again.Records) != count {
				t.Fatal("read replay", err)
			}
			if err := repo.AbortPreparing(context.Background(), "owner", plan.ID()); err == nil {
				t.Fatal("active decision aborted")
			}
		})
	}
}
func TestNativeGenerationAdmissionRollbackAndLateRevocation(t *testing.T) {
	for _, table := range []string{"visual_generation_tasks", "visual_generation_batches", "visual_generation_dispatches", "dispatch"} {
		t.Run(table, func(t *testing.T) {
			s, repo, plan, batch := intakeFixture(t, 4, true)
			repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
			cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`CREATE TRIGGER ignore_intake BEFORE INSERT ON ` + table + ` BEGIN SELECT RAISE(IGNORE); END`); err != nil {
				t.Fatal(err)
			}
			out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, cap, intakeFresh)
			if err == nil || len(out.Permits) != 0 || len(out.Records) != 0 || len(out.Result) != 0 {
				t.Fatal("IGNORE acknowledged")
			}
			if countIntake(t, s, "dispatch") != 0 || countIntake(t, s, "visual_generation_tasks") != 0 {
				t.Fatal("partial SQL")
			}
			canvas, _ := s.Canvas(context.Background(), "owner", plan.Project())
			if canvas.Revision != 0 {
				t.Fatal("rollback changed canvas")
			}
		})
	}
	s, repo, plan, batch := intakeFixture(t, 1, false)
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
	cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	revoked := errors.New("revoked")
	out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, cap, func(context.Context) error {
		calls++
		if calls > 1 {
			return revoked
		}
		return nil
	})
	if !errors.Is(err, revoked) || len(out.Records) != 1 || len(out.Permits) != 0 || countIntake(t, s, "visual_generation_tasks") != 1 {
		t.Fatal("late revocation lost committed facts", err)
	}
	again, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, nil, intakeFresh)
	if err != nil || len(again.Permits) != 0 || len(again.Records) != 1 {
		t.Fatal("late decision regained permit", err)
	}
}
func TestNativeGenerationConcurrentStartHasOneIdentity(t *testing.T) {
	_, repo, plan, batch := intakeFixture(t, 1, false)
	var group sync.WaitGroup
	var created int
	var lock sync.Mutex
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			out, new, err := repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
			if err != nil || out.Plan.ID() != plan.ID() {
				t.Error(err)
				return
			}
			if new {
				lock.Lock()
				created++
				lock.Unlock()
			}
		}()
	}
	group.Wait()
	if created != 1 {
		t.Fatal(created)
	}
}
