package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

// DispatchStore returns this exact already-attached component. It exposes no
// database or initialization capability; Runner.StartOwned still checks that
// its opaque permit belongs to this same component pointer.
func (s *GenerationIntakes) DispatchStore() *dispatch.Store {
	if s == nil {
		return nil
	}
	return s.dispatch
}

type generationJobRuntime struct {
	status                                                               string
	revision                                                             int64
	progress                                                             int
	providerTask, submitted, completed, url, asset, errorText, execution sql.NullString
}

func (v generationJobRuntime) unissued() bool {
	return v.status == "queued" && v.revision == 0 && v.progress == 0 && !v.providerTask.Valid && !v.submitted.Valid && !v.completed.Valid && !v.url.Valid && !v.asset.Valid && !v.errorText.Valid && !v.execution.Valid
}
func sameJobRecord(ctx context.Context, q query, record dispatch.Record) error {
	if record.ID == "" || record.Owner == "" || len(record.Legacy) > 0 || record.Envelope.Schema != 2 {
		return intakeConflict()
	}
	var id, owner, fp, status string
	var task, raw sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT id,owner,fingerprint,status,task_id,result FROM dispatch WHERE id=? AND owner=?`, record.ID, record.Owner).Scan(&id, &owner, &fp, &status, &task, &raw); err != nil {
		return err
	}
	expected, err := json.Marshal(record.Envelope)
	if err != nil || !raw.Valid || !bytes.Equal([]byte(raw.String), expected) || id != record.ID || owner != record.Owner || fp != record.Fingerprint || status != record.Status || task.String != record.TaskID {
		return intakeConflict()
	}
	return nil
}
func jobRequestFingerprint(plan generation.Plan, request protocol.Execution) string {
	// PrepareExecution sets no messages/tools; public normalization later turns
	// those nil slices into empty arrays. Restore only those known defaults for
	// the exact intake fingerprint, preserving all dynamic numbers verbatim.
	request.Messages = nil
	request.Tools = nil
	raw, _ := json.Marshal(request)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(plan.Digest()+"\x00"+request.RequestID+"\x00"), raw...)))
}
func readNativeGenerationJob(ctx context.Context, q query, owner, taskID string, record dispatch.Record) (generation.Job, generationJobRuntime, error) {
	var job generation.Job
	var runtime generationJobRuntime
	var planID, projectID, kind, providerKind, providerName, modelSlug, payload, revision string
	var providerID, modelID sql.NullString
	err := q.QueryRowContext(ctx, `SELECT d.plan_id,t.project_id,t.generation_kind,t.provider_id,t.model_id,t.provider_kind,t.provider_name,t.model_slug,t.request_payload,t.input_revision,t.status,t.revision,t.progress,t.provider_task_id,t.submitted_at,t.completed_at,t.result_url,t.result_asset_id,t.error_message,t.execution_info FROM visual_generation_tasks t JOIN visual_workshop_projects p ON p.id=t.project_id AND p.owner_user_id=t.owner_user_id JOIN visual_generation_dispatches d ON d.task_id=t.id AND d.owner_user_id=t.owner_user_id JOIN visual_native_generation_intakes i ON i.id=d.plan_id AND i.owner_user_id=t.owner_user_id AND i.project_id=t.project_id JOIN visual_generation_decisions n ON n.id=i.id AND n.owner_user_id=i.owner_user_id AND n.project_id=i.project_id AND n.state='active' WHERE t.id=? AND t.owner_user_id=?`, taskID, owner).Scan(&planID, &projectID, &kind, &providerID, &modelID, &providerKind, &providerName, &modelSlug, &payload, &revision, &runtime.status, &runtime.revision, &runtime.progress, &runtime.providerTask, &runtime.submitted, &runtime.completed, &runtime.url, &runtime.asset, &runtime.errorText, &runtime.execution)
	if err != nil {
		return job, runtime, err
	}
	stored, _, err := readIntakeByID(ctx, q, owner, planID)
	if err != nil {
		return job, runtime, err
	}
	if stored.State != "active" || stored.Plan.Project() != projectID || record.Owner != owner || record.ID != taskID {
		return job, runtime, intakeConflict()
	}
	selection, err := stored.Plan.Selection()
	if err != nil {
		return job, runtime, err
	}
	tasks, err := stored.Plan.Tasks()
	if err != nil {
		return job, runtime, err
	}
	var selected *generation.Task
	for i := range tasks {
		if tasks[i].ID == taskID {
			selected = &tasks[i]
			break
		}
	}
	if selected == nil {
		return job, runtime, intakeConflict()
	}
	payloads, err := stored.Plan.Payloads()
	if err != nil {
		return job, runtime, err
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(selected.Request.Arguments, &args) != nil {
		return job, runtime, intakeConflict()
	}
	if !providerID.Valid || !modelID.Valid || providerID.String != selection.ProviderID || modelID.String != selection.ModelID || providerKind != selection.ProviderKind || providerName != selection.ProviderName || modelSlug != selection.ModelSlug || kind != intakeText(args["kind"]) || payload != string(payloads[taskID]) || revision != string(selected.InputRevision) {
		return job, runtime, intakeConflict()
	}
	request := record.Envelope.Request
	capability := map[string]string{"image": "image_generation", "video": "video_generation", "audio": "audio_generation"}[kind]
	if request.RequestID != taskID || request.ApplicationID != "dsh-visual-workshop" || request.SessionID != projectID || request.ConnectionID != selection.ProviderID || request.Model != selection.ModelSlug || request.Kind != "model" || request.Capability != capability || request.Prompt != intakeText(args["prompt"]) || len(request.Messages) != 0 || len(request.Tools) != 0 || record.Fingerprint != jobRequestFingerprint(stored.Plan, request) || record.Envelope.Input != (dispatch.Input{}) || record.Envelope.ResourceID != "" {
		return job, runtime, intakeConflict()
	}
	if err := sameJobRecord(ctx, q, record); err != nil {
		return job, runtime, err
	}
	return generation.Job{Intake: stored, Record: record}, runtime, nil
}

// NativeGenerationJob reads only exact native associations. It deliberately
// refuses unclassified Source rows and never creates a dispatch or worker.
func (s *GenerationIntakes) NativeGenerationJob(ctx context.Context, owner, taskID string) (generation.Job, error) {
	var out generation.Job
	record, err := s.dispatch.Get(ctx, owner, taskID)
	if err != nil {
		return out, err
	}
	tx, err := s.projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, _, err = readNativeGenerationJob(ctx, tx, owner, taskID, record)
	if err != nil {
		return generation.Job{}, err
	}
	if err := tx.Rollback(); err != nil {
		return generation.Job{}, err
	}
	return out, ctx.Err()
}
