package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type resultBusinessCore struct {
	data  []byte
	calls atomic.Int32
}

func (c *resultBusinessCore) CopyResource(ctx context.Context, token string, r protocol.Resource, max int64, w io.Writer) error {
	c.calls.Add(1)
	if token != "private-token" || int64(len(c.data)) != r.ByteSize || fmt.Sprintf("%x", sha256.Sum256(c.data)) != r.SHA256 {
		return intakeConflict()
	}
	_, err := w.Write(c.data)
	return err
}
func resultBusinessFixture(t *testing.T, count int, target bool) (*Projects, *GenerationResults, []generation.Job, []protocol.Task, generationrun.Subject, *resultAuthority, *resultBusinessCore) {
	return resultBusinessFixtureOptions(t, count, target, false)
}
func resultBusinessFixtureOptions(t *testing.T, count int, target, withRefs bool) (*Projects, *GenerationResults, []generation.Job, []protocol.Task, generationrun.Subject, *resultAuthority, *resultBusinessCore) {
	t.Helper()
	ctx := context.Background()
	s, files, filesDB := fixtureAssets(t)
	p := createCanvasProject(t, s)
	if target {
		if _, err := s.db.Exec(`UPDATE visual_canvas_documents SET nodes=? WHERE project_id=?`, `[{"id":"target","kind":"image","title":"原节点","position":{"x":0,"y":0}}]`, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := NewGenerationIntakes(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	plan := intakePlan(t, s, p.ID, count, target, true)
	resources := map[string]protocol.Resource{}
	if withRefs {
		id := canvasImage(t, files, filesDB, p.ID, "result-input", true)
		raw, _ := json.Marshal(map[string]any{"kind": "image", "model_id": "model", "prompt": "Synthetic intake", "reference_asset_id": id})
		input, err := generationinput.Normalize(raw)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := s.PrepareGenerationSnapshot(ctx, "owner", p.ID, raw, generationinput.DefaultRules())
		if err != nil {
			t.Fatal(err)
		}
		selection, _ := plan.Selection()
		plan, err = generation.Build(p.ID, selection, input, snapshot, count)
		if err != nil {
			t.Fatal(err)
		}
		facts, err := NewGenerationOriginals(s, files).Freeze(ctx, "owner", p.ID, plan.ID(), []string{id}, intakeFresh)
		if err != nil {
			t.Fatal(err)
		}
		plan, err = plan.BindOriginals(facts)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range facts {
			resources[o.ID] = protocol.Resource{ID: "core-input-" + o.ID, Name: o.Name, MIMEType: o.MIME, ByteSize: o.Bytes, SHA256: o.SHA256, ApplicationID: generationresult.ApplicationID}
		}
	}
	var batch *generation.Batch
	if count > 1 {
		batch = &generation.Batch{GridSize: count, GridOutput: "nodes"}
	}
	actor := intakeActor(t, "session")
	if _, _, err = repo.Start(ctx, "request", plan, actor, batch, intakeFresh); err != nil {
		t.Fatal(err)
	}
	admission, err := repo.CommitPrepared(ctx, plan, resources, batch, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	authority := &resultAuthority{}
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9361", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: bytes.Repeat([]byte("s"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{12, 34, 56, 255})
	var body bytes.Buffer
	png.Encode(&body, img)
	core := &resultBusinessCore{data: body.Bytes()}
	fileRepo, err := NewGenerationResultFiles(ctx, filesDB)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	r := &GenerationResults{Intakes: repo, Jobs: host.BackgroundJobs(), Files: generationresult.Materializer{Repository: fileRepo, Originals: generationresult.AssetOriginals{Store: files}, Core: core, StagingRoot: root}}
	subject := generationrun.Subject{Owner: "owner", Token: "private-token", Actor: actor}
	var jobs []generation.Job
	var tasks []protocol.Task
	for i, record := range admission.Records {
		job, err := repo.NativeGenerationJob(ctx, "owner", record.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = repo.MarkGenerationIssuing(ctx, job, actor); err != nil {
			t.Fatal(err)
		}
		record, err = repo.DispatchStore().BeginSubmit(ctx, "owner", record.ID)
		if err != nil {
			t.Fatal(err)
		}
		task := protocol.Task{ID: fmt.Sprintf("core-task-%d", i), Request: record.Envelope.Request, Status: "completed", Progress: 100, CreatedAt: 1, UpdatedAt: 2}
		resource := protocol.Resource{ID: fmt.Sprintf("core-resource-%d", i), Name: "image.png", MIMEType: "image/png", ByteSize: int64(body.Len()), SHA256: fmt.Sprintf("%x", sha256.Sum256(body.Bytes())), ApplicationID: generationresult.ApplicationID}
		result, _ := json.Marshal(map[string]any{"resources": []protocol.Resource{resource}, "exact": json.Number("9007199254740993")})
		task.Outcome = &protocol.TaskOutcome{Status: "completed", Result: result, RecordedAt: 2}
		record, err = repo.DispatchStore().BindTask(ctx, "owner", record.ID, task)
		if err != nil {
			t.Fatal(err)
		}
		job.Record = record
		job = saveConfirmedResult(t, r, job, task)
		if err = r.Observe(ctx, subject, job, task); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
		tasks = append(tasks, task)
	}
	return s, r, jobs, tasks, subject, authority, core
}
func TestGenerationPublicationSingleAndGridRealAssetAndStableHistory(t *testing.T) {
	for _, n := range []int{1, 4, 9} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s, r, jobs, tasks, subject, _, core := resultBusinessFixture(t, n, n > 1)
			ctx := context.Background()
			for i, j := range jobs {
				if err := r.Publish(ctx, subject, j, tasks[i]); err != nil {
					t.Fatal(i, err)
				}
			}
			canvas, err := s.Canvas(ctx, "owner", jobs[0].Intake.Plan.Project())
			if err != nil {
				t.Fatal(err)
			}
			var nodes []entityedit.Item
			json.Unmarshal(canvas.Nodes, &nodes)
			if len(nodes) != n {
				t.Fatal("wrong node count", len(nodes))
			}
			for _, node := range nodes {
				if canvasItemString(node, "asset_id") == "" || canvasItemString(node, "final_output_id") == "" || canvasItemString(node, "asset_id") == "core-resource-0" {
					t.Fatal("not actual application output")
				}
			}
			if countIntake(t, s, "visual_node_outputs") != n {
				t.Fatal("wrong history count")
			}
			for i, j := range jobs {
				state, _, _ := resultState(t, s, j)
				if state != "completed" {
					t.Fatal(state)
				}
				if err = r.Publish(ctx, subject, j, tasks[i]); err != nil {
					t.Fatal("replay", err)
				}
			}
			if core.calls.Load() != int32(n) || countIntake(t, s, "visual_node_outputs") != n {
				t.Fatal("replay copied another original")
			}
			if n > 1 {
				var state string
				var done int
				s.db.QueryRow(`SELECT status,completed_count FROM visual_generation_batches WHERE id=?`, jobs[0].Intake.Plan.ID()).Scan(&state, &done)
				if state != "completed" || done != n {
					t.Fatal("batch not completed", state, done)
				}
			}
		})
	}
}
func TestGenerationPublicationKnownRollbackKeepsActualAssetForRetry(t *testing.T) {
	for _, mode := range []string{"IGNORE", "ABORT,'synthetic rollback'"} {
		t.Run(mode, func(t *testing.T) {
			s, r, jobs, tasks, subject, _, core := resultBusinessFixture(t, 1, false)
			ctx := context.Background()
			if _, err := s.db.Exec(`CREATE TRIGGER deny_result BEFORE INSERT ON visual_node_outputs BEGIN SELECT RAISE(` + mode + `); END`); err != nil {
				t.Fatal(err)
			}
			if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err == nil {
				t.Fatal("ignored history write acknowledged")
			}
			state, _, _ := resultState(t, s, jobs[0])
			if state != "processing" || countIntake(t, s, "visual_node_outputs") != 0 {
				t.Fatal("rollback changed business")
			}
			s.db.Exec(`DROP TRIGGER deny_result`)
			if err := r.Publish(ctx, subject, jobs[0], tasks[0]); err != nil {
				t.Fatal(err)
			}
			if core.calls.Load() != 1 || countIntake(t, s, "visual_node_outputs") != 1 {
				t.Fatal("asset was recopied")
			}
		})
	}
}

func TestGenerationPublicationConcurrentDeliveryHasOneOriginalAndSourceKey(t *testing.T) {
	s, r, jobs, tasks, subject, _, core := resultBusinessFixture(t, 1, false)
	var wg sync.WaitGroup
	var success atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r.Publish(context.Background(), subject, jobs[0], tasks[0]) == nil {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() == 0 {
		t.Fatal("no delivery succeeded")
	}
	if core.calls.Load() != 1 || countIntake(t, s, "visual_node_outputs") != 1 {
		t.Fatal("concurrent delivery duplicated original/history")
	}
	state, _, _ := resultState(t, s, jobs[0])
	if state != "completed" {
		t.Fatal(state)
	}
}
func TestGenerationPublicationDeletedOrReassignedNodeDoesNotOverwriteNewEdit(t *testing.T) {
	for _, mode := range []string{"deleted", "reassigned"} {
		t.Run(mode, func(t *testing.T) {
			s, r, jobs, tasks, subject, _, _ := resultBusinessFixture(t, 1, true)
			var raw string
			if mode == "deleted" {
				raw = "[]"
			} else {
				raw = `[{"id":"target","kind":"image","title":"新任务拥有","generation_task_id":"new-task","position":{"x":0,"y":0}}]`
			}
			s.db.Exec(`UPDATE visual_canvas_documents SET nodes=?,revision=revision+1 WHERE project_id=?`, raw, jobs[0].Intake.Plan.Project())
			if err := r.Publish(context.Background(), subject, jobs[0], tasks[0]); err != nil {
				t.Fatal(err)
			}
			canvas, _ := s.Canvas(context.Background(), "owner", jobs[0].Intake.Plan.Project())
			var expected, actual any
			json.Unmarshal([]byte(raw), &expected)
			json.Unmarshal(canvas.Nodes, &actual)
			a, _ := json.Marshal(expected)
			b, _ := json.Marshal(actual)
			if !bytes.Equal(a, b) {
				t.Fatal("new edit overwritten", string(canvas.Nodes))
			}
			if mode == "reassigned" {
				var final int
				s.db.QueryRow(`SELECT is_final FROM visual_node_outputs WHERE source_key=?`, "task:"+jobs[0].Record.ID).Scan(&final)
				if final != 0 {
					t.Fatal("late task became final")
				}
			}
		})
	}
}
