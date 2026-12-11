package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

const nativeGenerationMarker = "native-visual-generation-v1"

var intakeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type GenerationIntakes struct {
	projects *Projects
	dispatch *dispatch.Store
	live     sync.Map
}

func NewGenerationIntakes(ctx context.Context, projects *Projects) (*GenerationIntakes, error) {
	if projects == nil || projects.db == nil {
		return nil, intakeConflict()
	}
	if err := sqlite.Check(ctx, projects.db, "visual", schema.Registries()["visual"]); err != nil {
		return nil, err
	}
	calls, err := dispatch.Attach(ctx, projects.db, "visual")
	if err != nil {
		return nil, err
	}
	return &GenerationIntakes{projects: projects, dispatch: calls}, nil
}
func intakeConflict() error {
	return fault.New(409, "generation_intake_conflict", "原生成请求、计划或准备状态不匹配；不会重新领取执行权")
}
func (s *GenerationIntakes) PrepareGenerationSnapshot(ctx context.Context, owner, id string, raw json.RawMessage, rules generationinput.ReferenceRules) (generation.Snapshot, error) {
	return s.projects.PrepareGenerationSnapshot(ctx, owner, id, raw, rules)
}
func intakeFingerprint(plan generation.Plan, batch *generation.Batch) (string, error) {
	original, err := plan.Original()
	if err != nil {
		return "", err
	}
	if err := batch.Validate(plan); err != nil {
		return "", err
	}
	return generation.InputFingerprint(plan.Owner(), plan.Project(), original, batch)
}
func decodeIntakeRow(row scanner) (generation.StoredIntake, string, error) {
	var out generation.StoredIntake
	var id, owner, project, fp, planSHA, decisionSHA, marker, source string
	var planRaw, actorRaw, batchRaw []byte
	var version int
	err := row.Scan(&id, &owner, &project, &out.RequestID, &fp, &planSHA, &planRaw, &actorRaw, &batchRaw, &version, &out.State, &decisionSHA, &marker, &source)
	if err == sql.ErrNoRows {
		return out, "", fault.New(404, "not_found", "原生生成准备记录不存在")
	}
	if err != nil {
		return out, "", err
	}
	if version != 1 || len(planRaw) > generation.MaxPrivatePlanBytes || len(actorRaw) > 4096 || len(batchRaw) > 1024 || marker != nativeGenerationMarker || source != nativeGenerationMarker || decisionSHA != planSHA || !intakeID.MatchString(out.RequestID) || (out.State != "preparing" && out.State != "active" && out.State != "aborted") {
		return generation.StoredIntake{}, "", intakeConflict()
	}
	out.Plan, err = generation.RestorePlan(planRaw, planSHA)
	if err != nil {
		return generation.StoredIntake{}, "", err
	}
	out.Actor, err = apphost.RestoreBackgroundJobAuthorization(actorRaw)
	if err != nil {
		return generation.StoredIntake{}, "", err
	}
	canonicalActor, err := out.Actor.PrivateJSON()
	if err != nil || !bytes.Equal(actorRaw, canonicalActor) || !out.Actor.MatchesIdentity(owner, "dsh-visual-workshop") || out.Plan.ID() != id || out.Plan.Owner() != owner || out.Plan.Project() != project {
		return generation.StoredIntake{}, "", intakeConflict()
	}
	d := json.NewDecoder(bytes.NewReader(batchRaw))
	d.DisallowUnknownFields()
	if d.Decode(&out.Batch) != nil || d.Decode(new(any)) != io.EOF || out.Batch.Validate(out.Plan) != nil {
		return generation.StoredIntake{}, "", intakeConflict()
	}
	actual, err := intakeFingerprint(out.Plan, out.Batch)
	if err != nil || actual != fp {
		return generation.StoredIntake{}, "", intakeConflict()
	}
	return out, fp, nil
}

const intakeSelect = `SELECT i.id,i.owner_user_id,i.project_id,i.request_id,i.input_sha256,i.plan_sha256,i.plan_json,i.actor_json,i.batch_json,i.version,d.state,d.plan_sha256,d.source_assertion,d.source_path FROM visual_native_generation_intakes i JOIN visual_generation_decisions d ON d.id=i.id AND d.owner_user_id=i.owner_user_id AND d.project_id=i.project_id JOIN visual_workshop_projects p ON p.id=i.project_id AND p.owner_user_id=i.owner_user_id WHERE i.owner_user_id=? AND `

func (s *GenerationIntakes) Get(ctx context.Context, owner, requestID string) (generation.StoredIntake, error) {
	out, _, err := decodeIntakeRow(s.projects.db.QueryRowContext(ctx, intakeSelect+`i.request_id=?`, owner, requestID))
	return out, err
}
func readIntakeByID(ctx context.Context, q query, owner, id string) (generation.StoredIntake, string, error) {
	return decodeIntakeRow(q.QueryRowContext(ctx, intakeSelect+`i.id=?`, owner, id))
}
func (s *GenerationIntakes) Start(ctx context.Context, requestID string, plan generation.Plan, actor apphost.BackgroundJobAuthorization, batch *generation.Batch, fresh func(context.Context) error) (out generation.StoredIntake, created bool, err error) {
	if !plan.OriginalsReady() || !intakeID.MatchString(requestID) || !actor.MatchesIdentity(plan.Owner(), "dsh-visual-workshop") || fresh == nil {
		return out, false, intakeConflict()
	}
	raw, err := plan.PrivateJSON()
	if err != nil {
		return out, false, err
	}
	actorRaw, err := actor.PrivateJSON()
	if err != nil {
		return out, false, err
	}
	fp, err := intakeFingerprint(plan, batch)
	if err != nil {
		return out, false, err
	}
	batchRaw, err := json.Marshal(batch)
	if err != nil {
		return out, false, err
	}
	if err = fresh(ctx); err != nil {
		return out, false, err
	}
	err = sqlite.Transaction(ctx, s.projects.db, func(tx *sql.Tx) error {
		previous, priorFP, readErr := decodeIntakeRow(tx.QueryRowContext(ctx, intakeSelect+`i.request_id=?`, plan.Owner(), requestID))
		if readErr == nil {
			if fp != priorFP {
				return intakeConflict()
			}
			out = previous
			return nil
		}
		var missing *fault.Error
		if !errors.As(readErr, &missing) || missing.Status != 404 {
			return readErr
		}
		if _, err := load(ctx, tx, plan.Owner(), plan.Project()); err != nil {
			return err
		}
		if err := canvasWriteOne(ctx, tx, `INSERT INTO visual_generation_decisions(id,owner_user_id,project_id,plan_sha256,state,source_path,source_assertion,updated_at) VALUES(?,?,?,?,'preparing',?,?,?)`, plan.ID(), plan.Owner(), plan.Project(), plan.Digest(), nativeGenerationMarker, nativeGenerationMarker, stamp()); err != nil {
			return err
		}
		if err := canvasWriteOne(ctx, tx, `INSERT INTO visual_native_generation_intakes(id,owner_user_id,project_id,request_id,input_sha256,plan_sha256,plan_json,actor_json,batch_json,version) VALUES(?,?,?,?,?,?,?,?,?,1)`, plan.ID(), plan.Owner(), plan.Project(), requestID, fp, plan.Digest(), string(raw), string(actorRaw), string(batchRaw)); err != nil {
			return err
		}
		var readErr2 error
		out, _, readErr2 = readIntakeByID(ctx, tx, plan.Owner(), plan.ID())
		if readErr2 != nil {
			return readErr2
		}
		actualActor, _ := out.Actor.PrivateJSON()
		actualBatch, _ := json.Marshal(out.Batch)
		if out.Plan.Digest() != plan.Digest() || out.RequestID != requestID || out.State != "preparing" || !bytes.Equal(actualActor, actorRaw) || !bytes.Equal(actualBatch, batchRaw) {
			return intakeConflict()
		}
		created = true
		return nil
	})
	if err != nil {
		return out, false, err
	}
	if err = fresh(ctx); err != nil {
		return out, created, err
	}
	if created {
		s.live.LoadOrStore(plan.ID(), &generationIntakeGate{live: true})
	}
	return out, created, nil
}

// AbortPreparing can retire only a positively unactivated native decision. A
// committed/unknown dispatch is retained; this is never an execution rollback.
func (s *GenerationIntakes) AbortPreparing(ctx context.Context, owner, planID string) error {
	return sqlite.Transaction(ctx, s.projects.db, func(tx *sql.Tx) error {
		stored, _, err := readIntakeByID(ctx, tx, owner, planID)
		if err != nil {
			return err
		}
		if stored.State == "aborted" {
			return nil
		}
		if stored.State != "preparing" {
			return intakeConflict()
		}
		tasks, err := stored.Plan.Tasks()
		if err != nil {
			return err
		}
		for _, task := range tasks {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM dispatch WHERE id=?`, task.ID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return intakeConflict()
			}
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_generation_dispatches WHERE plan_id=?`, planID).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return intakeConflict()
		}
		return canvasWriteOne(ctx, tx, `UPDATE visual_generation_decisions SET state='aborted',updated_at=? WHERE id=? AND owner_user_id=? AND state='preparing'`, stamp(), planID, owner)
	})
}

// A durable preparing row is data only. This gate exists solely in the process
// that observed its new Start COMMIT and final authorization as successful.
type generationIntakeGate struct {
	mu   sync.Mutex
	live bool
}

func (s *GenerationIntakes) gate(planID string) *generationIntakeGate {
	if raw, ok := s.live.Load(planID); ok {
		return raw.(*generationIntakeGate)
	}
	return nil
}
