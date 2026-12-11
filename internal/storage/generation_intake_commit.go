package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func intakeSameBatch(a, b *generation.Batch) bool {
	x, ex := json.Marshal(a)
	y, ey := json.Marshal(b)
	return ex == nil && ey == nil && bytes.Equal(x, y)
}
func intakeText(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}
func intakeCanvasInput(plan generation.Plan, batch *generation.Batch) (project.GenerationCanvasInput, error) {
	var out project.GenerationCanvasInput
	original, err := plan.Original()
	if err != nil {
		return out, err
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(original.Arguments, &args) != nil {
		return out, intakeConflict()
	}
	out.Kind = intakeText(args["kind"])
	out.NodeID = intakeText(args["canvas_node_id"])
	if out.NodeID != "" {
		var rev jsonio.Integer64
		if rev.UnmarshalJSON(args["expected_canvas_revision"]) != nil || rev < 0 {
			return out, intakeConflict()
		}
		out.ExpectedRevision = int64(rev)
	}
	tasks, err := plan.Tasks()
	if err != nil {
		return out, err
	}
	for _, task := range tasks {
		out.TaskIDs = append(out.TaskIDs, task.ID)
	}
	if batch != nil {
		out.BatchID = plan.ID()
		out.GridOutput = batch.GridOutput
	}
	return out, nil
}
func readIntakeResult(ctx context.Context, q sqlite.RowQuery, owner string, plan generation.Plan, batch *generation.Batch) (json.RawMessage, error) {
	table, model, id := "visual_generation_tasks", "GenerationTaskOut", ""
	tasks, err := plan.Tasks()
	if err != nil {
		return nil, err
	}
	id = tasks[0].ID
	if batch != nil {
		table, model, id = "visual_generation_batches", "GenerationBatchOut", plan.ID()
	}
	rows, err := sqlite.JSONRows(ctx, q, `SELECT t.* FROM `+table+` t JOIN visual_workshop_projects p ON p.id=t.project_id WHERE t.id=? AND t.owner_user_id=? AND p.owner_user_id=?`, map[string]bool{"request_payload": true, "execution_info": true, "child_task_ids": true}, id, owner, owner)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, intakeConflict()
	}
	return contracts.Read(model, generationProjection(rows[0], batch != nil))
}

// Commit makes the local dispatch, Visual task(s), batch, canvas bindings and
// input retention decision atomic. Resources come from the owning upload port,
// never an HTTP body. Only the new known COMMIT returns opaque IssuePermits.
func (s *GenerationIntakes) Commit(ctx context.Context, plan generation.Plan, resources map[string]protocol.Resource, batch *generation.Batch, cap *GenerationRetention, fresh func(context.Context) error) (out generation.Admission, err error) {
	if fresh == nil || !plan.OriginalsReady() {
		return out, intakeConflict()
	}
	if err = fresh(ctx); err != nil {
		return out, err
	}
	if err = batch.Validate(plan); err != nil {
		return out, err
	}
	gate := s.gate(plan.ID())
	if gate != nil {
		gate.mu.Lock()
		defer gate.mu.Unlock()
	}
	stored, _, err := readIntakeByID(ctx, s.projects.db, plan.Owner(), plan.ID())
	if err != nil {
		return out, err
	}
	if stored.Plan.Digest() != plan.Digest() || !intakeSameBatch(stored.Batch, batch) || stored.State == "aborted" {
		return out, intakeConflict()
	}
	if stored.State == "preparing" {
		if gate == nil || !gate.live {
			return out, intakeConflict()
		}
		if err = cap.matches(s, plan); err != nil {
			return out, err
		}
	}
	originals, err := plan.Originals()
	if err != nil {
		return out, err
	}
	if len(originals) != len(resources) {
		return out, intakeConflict()
	}
	for _, o := range originals {
		r, ok := resources[o.ID]
		if !ok || r.Name != o.Name || r.MIMEType != o.MIME || r.ByteSize != o.Bytes || r.SHA256 != o.SHA256 {
			return out, intakeConflict()
		}
	}
	executions, err := plan.Executions(resources)
	if err != nil {
		return out, err
	}
	payloads, err := plan.Payloads()
	if err != nil {
		return out, err
	}
	tasks, err := plan.Tasks()
	if err != nil {
		return out, err
	}
	selection, err := plan.Selection()
	if err != nil {
		return out, err
	}
	canvasInput, err := intakeCanvasInput(plan, batch)
	if err != nil {
		return out, err
	}
	admissions := make([]dispatch.Admission, 0, len(tasks))
	for _, task := range tasks {
		execution := executions[task.ID]
		raw, err := json.Marshal(execution)
		if err != nil {
			return out, err
		}
		fp := fmt.Sprintf("%x", sha256.Sum256(append([]byte(plan.Digest()+"\x00"+task.ID+"\x00"), raw...)))
		admissions = append(admissions, dispatch.Admission{Owner: plan.Owner(), ID: task.ID, Fingerprint: fp, Envelope: dispatch.Envelope{Schema: 2, Request: execution}})
	}
	if stored.State == "preparing" {
		gate.live = false
	}
	applied := false
	records, permits, err := s.dispatch.AdmitManyOwned(ctx, admissions, func(tx *sql.Tx, _ []dispatch.Record) error {
		currentIntake, _, err := readIntakeByID(ctx, tx, plan.Owner(), plan.ID())
		if err != nil {
			return err
		}
		if currentIntake.State != "preparing" || currentIntake.Plan.Digest() != plan.Digest() || !intakeSameBatch(currentIntake.Batch, batch) {
			return intakeConflict()
		}
		if err := cap.matches(s, plan); err != nil {
			return err
		}
		original, err := plan.Original()
		if err != nil {
			return err
		}
		snapshot, err := prepareGenerationSnapshot(ctx, tx, plan.Owner(), plan.Project(), original, generationinput.ReferenceRules{FrameConstraints: selection.ReferenceRules.FrameConstraints, FrameReferenceSlots: selection.ReferenceRules.FrameReferenceSlots, SupportsSubject: selection.ReferenceRules.SupportsSubject})
		if err != nil {
			return err
		}
		if !plan.MatchesSnapshot(snapshot) {
			return intakeConflict()
		}
		if err := canvasAdmission(ctx, tx, plan.Owner(), plan.Project()); err != nil {
			return err
		}
		current, err := loadCanvas(ctx, tx, plan.Owner(), plan.Project())
		if err != nil {
			return err
		}
		candidate, bindings, err := project.AttachGenerationCanvas(current, canvasInput)
		if err != nil {
			return err
		}
		now := stamp()
		for _, task := range tasks {
			var request map[string]json.RawMessage
			if json.Unmarshal(task.Request.Arguments, &request) != nil {
				return intakeConflict()
			}
			var node any
			if value := bindings[task.ID]; value != "" {
				node = value
			}
			if err := canvasWriteOne(ctx, tx, `INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_id,model_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,input_revision,canvas_node_id,status,progress,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?, 'queued',0,0,?,?)`, task.ID, plan.Owner(), plan.Project(), selection.ProviderID, selection.ModelID, selection.ProviderKind, intakeText(request["kind"]), selection.ProviderName, selection.ModelSlug, string(payloads[task.ID]), string(task.InputRevision), node, now, now); err != nil {
				return err
			}
			if err := canvasWriteOne(ctx, tx, `INSERT INTO visual_generation_dispatches(task_id,owner_user_id,plan_id,provider_revision,checked_at) VALUES(?,?,?,-1,?)`, task.ID, plan.Owner(), plan.ID(), now); err != nil {
				return err
			}
		}
		if batch != nil {
			ids := make([]string, 0, len(tasks))
			for _, task := range tasks {
				ids = append(ids, task.ID)
			}
			rawIDs, _ := json.Marshal(ids)
			var node any
			if canvasInput.NodeID != "" {
				node = canvasInput.NodeID
			}
			if err := canvasWriteOne(ctx, tx, `INSERT INTO visual_generation_batches(id,owner_user_id,project_id,batch_kind,grid_size,grid_output,child_task_ids,source_items,status,completed_count,failed_count,cancelled_count,generation_node_id,revision,created_at,updated_at) VALUES(?,?,?,'generation',?,?,?,'[]','queued',0,0,0,?,0,?,?)`, plan.ID(), plan.Owner(), plan.Project(), batch.GridSize, batch.GridOutput, string(rawIDs), node, now, now); err != nil {
				return err
			}
		}
		if candidate.Revision != current.Revision {
			if err := canvasWriteOne(ctx, tx, `UPDATE visual_canvas_documents SET nodes=?,revision=?,updated_at=? WHERE project_id=? AND revision=?`, string(candidate.Nodes), candidate.Revision, now, plan.Project(), current.Revision); err != nil {
				return err
			}
		}
		if err := s.projects.References.Record(ctx, tx, cap.prepared, 0, false); err != nil {
			return err
		}
		if err := canvasWriteOne(ctx, tx, `UPDATE visual_generation_decisions SET state='active',updated_at=? WHERE id=? AND owner_user_id=? AND state='preparing'`, now, plan.ID(), plan.Owner()); err != nil {
			return err
		}
		out.Result, err = readIntakeResult(ctx, tx, plan.Owner(), plan, batch)
		if err != nil {
			return err
		}
		applied = true
		return nil
	})
	out.Records = records
	out.Permits = permits
	if err != nil {
		out.Permits = nil
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			// Records read before a failed callback/known rollback are not
			// durable admission facts. Unknown COMMIT alone retains them.
			out.Records = nil
			out.Result = nil
			if cap != nil {
				err = errors.Join(err, s.AbortRetention(ctx, cap))
			}
		}
		return out, err
	}
	// Existing records are observation-only; no prior prepared/imported row can
	// enter the provider callback or regain an IssuePermit.
	if !applied {
		out.Result, err = readIntakeResult(ctx, s.projects.db, plan.Owner(), plan, batch)
		if err != nil {
			out.Permits = nil
			return out, err
		}
	}
	if applied {
		if err = s.projects.References.Deliver(ctx, plan.Owner(), cap.prepared.RequestID); err != nil {
			out.Permits = nil
			return out, fault.New(503, "retention_unconfirmed", "任务已准入，原件保留回执尚待核对；不会重新领取执行权")
		}
	}
	if err = fresh(ctx); err != nil {
		out.Permits = nil
		return out, err
	}
	return out, nil
}

// CommitPrepared keeps retention preparation outside the business transaction;
// old active records take only the read-only replay path.
func (s *GenerationIntakes) CommitPrepared(ctx context.Context, plan generation.Plan, resources map[string]protocol.Resource, batch *generation.Batch, fresh func(context.Context) error) (generation.Admission, error) {
	if fresh == nil {
		return generation.Admission{}, intakeConflict()
	}
	if err := fresh(ctx); err != nil {
		return generation.Admission{}, err
	}
	stored, _, err := readIntakeByID(ctx, s.projects.db, plan.Owner(), plan.ID())
	if err != nil {
		return generation.Admission{}, err
	}
	if stored.State == "active" {
		return s.Commit(ctx, plan, resources, batch, nil, fresh)
	}
	cap, err := s.PrepareRetention(ctx, plan, fresh)
	if err != nil {
		return generation.Admission{}, err
	}
	return s.Commit(ctx, plan, resources, batch, cap, fresh)
}

// Observe is a private repository read for an already authenticated owner. It
// returns only the original public task/batch DTO and existing local records;
// it never prepares originals, retention or an execution permit.
func (s *GenerationIntakes) Observe(ctx context.Context, owner, requestID string) (out generation.Admission, err error) {
	stored, err := s.Get(ctx, owner, requestID)
	if err != nil {
		return out, err
	}
	if stored.State != "active" {
		code, status := "generation_intake_unconfirmed", 503
		if stored.State == "aborted" {
			code, status = "generation_intake_aborted", 409
		}
		return out, fault.New(status, code, "原生成准备尚未激活或已中断；仅保留原事实，不重新执行")
	}
	selection, err := stored.Plan.Selection()
	if err != nil {
		return out, err
	}
	tasks, err := stored.Plan.Tasks()
	if err != nil {
		return out, err
	}
	for _, task := range tasks {
		record, err := s.dispatch.Get(ctx, owner, task.ID)
		if err != nil {
			return out, err
		}
		r := record.Envelope.Request
		if record.Envelope.Schema != 2 || r.RequestID != task.ID || r.ApplicationID != "dsh-visual-workshop" || r.SessionID != stored.Plan.Project() || r.ConnectionID != selection.ProviderID || r.Model != selection.ModelSlug || r.Kind != "model" {
			return out, intakeConflict()
		}
		out.Records = append(out.Records, record)
	}
	out.Result, err = readIntakeResult(ctx, s.projects.db, owner, stored.Plan, stored.Batch)
	return out, err
}
