package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type GenerationResultFiles interface {
	Materialize(context.Context, string, generationresult.Request, func(context.Context) error) (generationresult.Published, error)
}
type resultAssertion struct {
	Format         string          `json:"format"`
	TaskID         string          `json:"task_id"`
	CoreTaskID     string          `json:"core_task_id"`
	PlanSHA        string          `json:"plan_sha256"`
	OutcomeSHA     string          `json:"outcome_sha256"`
	RecoveryActor  json.RawMessage `json:"recovery_actor,omitempty"`
	AssetID        string          `json:"asset_id,omitempty"`
	ReceiptID      string          `json:"receipt_id,omitempty"`
	ReferenceID    string          `json:"reference_request_id,omitempty"`
	CanvasRevision int64           `json:"canvas_revision,omitempty"`
}

const resultAssertionFormat = "native-visual-result-v1"

func savedGenerationResult(job generation.Job, task protocol.Task) (generationresult.Request, error) {
	known, err := generation.CheckTaskReceipt(job.Record, task)
	if err != nil || !known || job.Record.Status != "completed" || task.Outcome.Status != "completed" || task.Status == "cancelled" || task.Status == "interrupted" {
		return generationresult.Request{}, intakeConflict()
	}
	var saved protocol.Task
	d := json.NewDecoder(bytes.NewReader(job.Record.Envelope.Value))
	d.UseNumber()
	if d.Decode(&saved) != nil {
		return generationresult.Request{}, intakeConflict()
	}
	known, err = generation.CheckTaskReceipt(job.Record, saved)
	a, _ := json.Marshal(saved.Outcome)
	b, _ := json.Marshal(task.Outcome)
	if err != nil || !known || !bytes.Equal(a, b) {
		return generationresult.Request{}, intakeConflict()
	}
	var value struct {
		Resources []protocol.Resource `json:"resources"`
	}
	if json.Unmarshal(task.Outcome.Result, &value) != nil || len(value.Resources) != 1 {
		return generationresult.Request{}, fault.New(409, "generation_result_outputs_unsupported", "结果输出数尚未支持；完整确认回执已保留，不重新生成")
	}
	selection, err := job.Intake.Plan.Selection()
	if err != nil {
		return generationresult.Request{}, err
	}
	tasks, err := job.Intake.Plan.Tasks()
	if err != nil {
		return generationresult.Request{}, err
	}
	var kind string
	for _, t := range tasks {
		if t.ID == job.Record.ID {
			var args map[string]json.RawMessage
			json.Unmarshal(t.Request.Arguments, &args)
			kind = intakeText(args["kind"])
			break
		}
	}
	name := path.Base(selection.ModelSlug) + "-" + job.Record.ID[:min(8, len(job.Record.ID))] + path.Ext(value.Resources[0].Name)
	req := generationresult.Request{Owner: job.Record.Owner, Project: job.Intake.Plan.Project(), TaskID: job.Record.ID, CoreTaskID: task.ID, OutcomeSHA256: fmt.Sprintf("%x", sha256.Sum256(a)), Resource: value.Resources[0], Filename: name, Kind: kind, Outcome: task.Outcome}
	return req, req.Validate()
}
func newResultAssertion(job generation.Job, req generationresult.Request) resultAssertion {
	return resultAssertion{Format: resultAssertionFormat, TaskID: job.Record.ID, CoreTaskID: req.CoreTaskID, PlanSHA: job.Intake.Plan.Digest(), OutcomeSHA: req.OutcomeSHA256}
}
func readResultAssertion(raw sql.NullString, job generation.Job, req generationresult.Request) (resultAssertion, error) {
	want := newResultAssertion(job, req)
	if !raw.Valid || raw.String == "" || raw.String == "null" {
		return want, nil
	}
	var a resultAssertion
	d := json.NewDecoder(bytes.NewBufferString(raw.String))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF || a.Format != want.Format || a.TaskID != want.TaskID || a.CoreTaskID != want.CoreTaskID || a.PlanSHA != want.PlanSHA || a.OutcomeSHA != want.OutcomeSHA {
		return a, intakeConflict()
	}
	if (a.AssetID == "") != (a.ReceiptID == "") || (a.AssetID == "") != (a.ReferenceID == "") || a.AssetID != "" && a.CanvasRevision < 1 {
		return a, intakeConflict()
	}
	return a, nil
}
func resultDispatchAssertion(ctx context.Context, q query, job generation.Job, req generationresult.Request) (resultAssertion, error) {
	var raw sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT retry_assertion FROM visual_generation_dispatches WHERE task_id=? AND owner_user_id=?`, job.Record.ID, job.Record.Owner).Scan(&raw); err != nil {
		return resultAssertion{}, err
	}
	return readResultAssertion(raw, job, req)
}

// Publish issues no generation request. The original owner and an exact saved
// Outcome are required before the independently-owned original publisher runs.
func (s *GenerationResults) Publish(ctx context.Context, subject generationrun.Subject, job generation.Job, task protocol.Task) error {
	if s == nil || s.Intakes == nil || s.Files == nil {
		return generationresult.Pending()
	}
	fresh, err := s.resultFresh(ctx, subject, job)
	if err != nil {
		return err
	}
	if err = fresh(ctx); err != nil {
		return err
	}
	current, err := s.Intakes.NativeGenerationJob(ctx, job.Record.Owner, job.Record.ID)
	if err != nil {
		return err
	}
	if !sameResultJob(job, current) {
		return intakeConflict()
	}
	req, err := savedGenerationResult(current, task)
	if err != nil {
		return err
	}
	var state string
	var pending sql.NullString
	if err = s.Intakes.projects.db.QueryRowContext(ctx, `SELECT t.status,d.pending_receipt_id FROM visual_generation_tasks t JOIN visual_generation_dispatches d ON d.task_id=t.id WHERE t.id=? AND t.owner_user_id=?`, job.Record.ID, job.Record.Owner).Scan(&state, &pending); err != nil {
		return err
	}
	if state == "cancelled" {
		return intakeConflict()
	}
	if state == "completed" {
		return s.checkCompletedResult(ctx, current, req, fresh)
	}
	if state != "processing" {
		return intakeConflict()
	}
	if pending.Valid {
		return s.finishPublishedResult(ctx, subject.Token, current, req, fresh)
	}
	published, err := s.Files.Materialize(ctx, subject.Token, req, fresh)
	if err != nil {
		return err
	} // a nonzero published fact with late denial is retained by the Assets repository
	if err = generationresult.ValidateAsset(req, published.Asset); err != nil {
		return err
	}
	if published.ReceiptID != req.ReceiptID() {
		return intakeConflict()
	}
	if err = fresh(ctx); err != nil {
		return err
	}
	if err = s.recordGenerationResult(ctx, current, req, published, fresh); err != nil {
		return err
	}
	return s.finishPublishedResult(ctx, subject.Token, current, req, fresh)
}

func (s *GenerationResults) checkCompletedResult(ctx context.Context, job generation.Job, req generationresult.Request, fresh func(context.Context) error) error {
	var id string
	if err := s.Intakes.projects.db.QueryRowContext(ctx, `SELECT result_asset_id FROM visual_generation_tasks WHERE id=? AND owner_user_id=? AND status='completed'`, job.Record.ID, job.Record.Owner).Scan(&id); err != nil {
		return err
	}
	a, err := resultDispatchAssertion(ctx, s.Intakes.projects.db, job, req)
	if err != nil {
		return err
	}
	if a.AssetID != id || a.ReceiptID != req.ReceiptID() {
		return intakeConflict()
	}
	return fresh(ctx)
}

func (s *GenerationResults) recordGenerationResult(ctx context.Context, job generation.Job, req generationresult.Request, published generationresult.Published, fresh func(context.Context) error) error {
	p, err := s.prepareGenerationOutput(ctx, job, req, published)
	if err != nil {
		return err
	}
	refs := s.Intakes.projects.References
	if refs == nil {
		return generationresult.Pending()
	}
	prepared, err := refs.PrepareAttempt(ctx, req.Owner, p.change)
	if err != nil {
		return err
	}
	abort := func(cause error) error {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(cause, refs.AbortAfterRollback(cleanup, prepared))
	}
	// A carried-unavailable input cannot be silently promoted from the independent
	// per-plan input set into a canvas set. Keep the original input hold instead.
	for _, id := range prepared.UnavailableAssets {
		if slices.Contains(p.required, id) {
			return abort(generationresult.Pending())
		}
	}
	if err = validatePreparedCanvas(canvasPreparation{Expectations: p.expected}, prepared); err != nil {
		return abort(err)
	}
	matched := false
	if prepared.Metadata != nil {
		for _, a := range *prepared.Metadata {
			if a.ID == published.Asset.ID {
				matched = a.Revision == published.Asset.Revision && a.ByteSize == published.Asset.ByteSize && a.OriginalFilename == published.Asset.OriginalFilename && a.MIMEType == published.Asset.MIMEType && a.Kind == published.Asset.Kind
			}
		}
	}
	if !matched {
		return abort(intakeConflict())
	}
	if err = fresh(ctx); err != nil {
		return abort(err)
	}
	err = sqlite.Transaction(ctx, s.Intakes.projects.db, func(tx *sql.Tx) error {
		latest, _, err := readNativeGenerationJob(ctx, tx, job.Record.Owner, job.Record.ID, job.Record)
		if err != nil {
			return err
		}
		if !sameResultJob(job, latest) {
			return intakeConflict()
		}
		frozenInputs, err := latest.Intake.Plan.References()
		if err != nil {
			return err
		}
		if p.change.ScopeID != latest.Intake.Plan.ID() || p.change.ResourceID != latest.Intake.Plan.Project() || !slices.Equal(p.required, frozenInputs) {
			return intakeConflict()
		}
		for _, id := range frozenInputs {
			if !slices.Contains(p.change.Assets, id) || p.change.CarriedAssets == nil || !slices.Contains(*p.change.CarriedAssets, id) {
				return intakeConflict()
			}
		}
		current, err := loadCanvas(ctx, tx, req.Owner, req.Project)
		if err != nil {
			return err
		}
		if current.Revision != p.current.Revision || !bytes.Equal(current.Nodes, p.current.Nodes) {
			return intakeConflict()
		}
		if err = canvasAdmission(ctx, tx, req.Owner, req.Project); err != nil {
			return err
		}
		var status string
		var revision int64
		var pending sql.NullString
		if err = tx.QueryRowContext(ctx, `SELECT t.status,t.revision,d.pending_receipt_id FROM visual_generation_tasks t JOIN visual_generation_dispatches d ON d.task_id=t.id WHERE t.id=? AND t.owner_user_id=?`, req.TaskID, req.Owner).Scan(&status, &revision, &pending); err != nil {
			return err
		}
		if status != "processing" || revision != p.taskRevision || pending.Valid {
			return intakeConflict()
		}
		ids, err := canvasNodeIDs(p.current.Nodes)
		if err != nil {
			return err
		}
		history, err := canvasHistoryAssets(ctx, tx, req.Owner, req.Project, ids, "")
		if err != nil {
			return err
		}
		if !slices.Equal(history, p.history) {
			return intakeConflict()
		}
		if p.node != nil {
			if err = registerGeneratedOutput(ctx, tx, req, published.Asset.ID, p.node, p.inputSnapshot, p.inputRevision, p.visible); err != nil {
				return err
			}
		}
		if p.visible {
			p.candidate.Nodes, err = json.Marshal(p.nodes)
			if err != nil {
				return err
			}
		}
		p.candidate.Revision = p.current.Revision + 1
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_canvas_documents SET nodes=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=?`, string(p.candidate.Nodes), stamp(), req.Project, p.current.Revision); err != nil {
			return err
		}
		a, err := resultDispatchAssertion(ctx, tx, job, req)
		if err != nil {
			return err
		}
		a.AssetID = published.Asset.ID
		a.ReceiptID = published.ReceiptID
		a.ReferenceID = prepared.RequestID
		a.CanvasRevision = p.candidate.Revision
		raw, _ := json.Marshal(a)
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_dispatches SET pending_asset_id=?,pending_receipt_id=?,remote_output_sha256=?,retry_assertion=? WHERE task_id=? AND owner_user_id=? AND pending_receipt_id IS NULL`, a.AssetID, a.ReceiptID, req.Resource.SHA256, string(raw), req.TaskID, req.Owner); err != nil {
			return err
		}
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET canvas_node_id=?,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND revision=?`, p.boundNode, stamp(), req.TaskID, req.Owner, p.taskRevision); err != nil {
			return err
		}
		return refs.Record(ctx, tx, prepared, p.candidate.Revision, false)
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			return abort(err)
		}
		return err
	}
	return fresh(ctx)
}

func (s *GenerationResults) finishPublishedResult(ctx context.Context, token string, job generation.Job, req generationresult.Request, fresh func(context.Context) error) error {
	a, err := resultDispatchAssertion(ctx, s.Intakes.projects.db, job, req)
	if err != nil {
		return err
	}
	if a.AssetID == "" || a.ReceiptID != req.ReceiptID() || s.Intakes.projects.References == nil {
		return intakeConflict()
	}
	if err = fresh(ctx); err != nil {
		return err
	}
	verified, err := s.Files.Materialize(ctx, token, req, fresh)
	if err != nil {
		return err
	}
	if verified.Asset.ID != a.AssetID || verified.ReceiptID != a.ReceiptID {
		return intakeConflict()
	}
	if err = s.Intakes.projects.References.Deliver(ctx, req.Owner, a.ReferenceID); err != nil {
		return err
	}
	if err = fresh(ctx); err != nil {
		return err
	}
	err = sqlite.Transaction(ctx, s.Intakes.projects.db, func(tx *sql.Tx) error {
		latest, _, err := readNativeGenerationJob(ctx, tx, req.Owner, req.TaskID, job.Record)
		if err != nil {
			return err
		}
		if !sameResultJob(job, latest) {
			return intakeConflict()
		}
		current, err := resultDispatchAssertion(ctx, tx, job, req)
		if err != nil {
			return err
		}
		x, _ := json.Marshal(current)
		y, _ := json.Marshal(a)
		if !bytes.Equal(x, y) {
			return intakeConflict()
		}
		var state string
		var revision int64
		var asset, receipt, hash sql.NullString
		if err = tx.QueryRowContext(ctx, `SELECT t.status,t.revision,d.pending_asset_id,d.pending_receipt_id,d.remote_output_sha256 FROM visual_generation_tasks t JOIN visual_generation_dispatches d ON d.task_id=t.id WHERE t.id=? AND t.owner_user_id=?`, req.TaskID, req.Owner).Scan(&state, &revision, &asset, &receipt, &hash); err != nil {
			return err
		}
		if state == "completed" {
			return nil
		}
		if state != "processing" || asset.String != a.AssetID || receipt.String != a.ReceiptID || hash.String != req.Resource.SHA256 {
			return intakeConflict()
		}
		var delivered string
		var resourceRevision int64
		if err = tx.QueryRowContext(ctx, `SELECT state,resource_revision FROM visual_canvas_reference_mutations WHERE owner_user_id=? AND request_id=?`, req.Owner, a.ReferenceID).Scan(&delivered, &resourceRevision); err != nil {
			return err
		}
		if delivered != "delivered" || resourceRevision != a.CanvasRevision {
			return generationresult.Pending()
		}
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_tasks SET status='completed',progress=100,result_asset_id=?,result_url=NULL,error_message=NULL,completed_at=?,revision=revision+1,updated_at=? WHERE id=? AND owner_user_id=? AND revision=? AND status='processing'`, a.AssetID, stamp(), stamp(), req.TaskID, req.Owner, revision); err != nil {
			return err
		}
		if err = canvasWriteOne(ctx, tx, `UPDATE visual_generation_dispatches SET pending_asset_id=NULL,pending_receipt_id=NULL,remote_output_sha256=NULL WHERE task_id=? AND owner_user_id=? AND pending_receipt_id=?`, req.TaskID, req.Owner, a.ReceiptID); err != nil {
			return err
		}
		return refreshGenerationBatch(ctx, tx, latest.Intake)
	})
	if err != nil {
		return err
	}
	return fresh(ctx)
}

var _ generationrun.ResultDelivery = (*GenerationResults)(nil)
