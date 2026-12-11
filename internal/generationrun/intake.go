// Package generationrun coordinates provider-owned generation use cases. Core
// remains the task executor; no supplier protocol or business SQL lives here.
package generationrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
)

type IntakeRepository interface {
	Get(context.Context, string, string) (generation.StoredIntake, error)
	Observe(context.Context, string, string) (generation.Admission, error)
	PrepareGenerationSnapshot(context.Context, string, string, json.RawMessage, generationinput.ReferenceRules) (generation.Snapshot, error)
	Start(context.Context, string, generation.Plan, apphost.BackgroundJobAuthorization, *generation.Batch, func(context.Context) error) (generation.StoredIntake, bool, error)
	CommitPrepared(context.Context, generation.Plan, map[string]protocol.Resource, *generation.Batch, func(context.Context) error) (generation.Admission, error)
	AbortPreparing(context.Context, string, string) error
}
type Catalog interface {
	GenerationModel(context.Context, string, protocol.GenerationModelRequest) (protocol.GenerationModel, error)
}
type Originals interface {
	Freeze(context.Context, string, string, string, []string, func(context.Context) error) ([]generation.Original, error)
	CheckFrozen(context.Context, generation.Plan, func(context.Context) error) error
}
type Uploads interface {
	Prepare(context.Context, string, coregeneration.UploadInput) (coregeneration.UploadRecord, *coregeneration.UploadPermit, error)
	UploadNew(context.Context, string, *coregeneration.UploadPermit) (coregeneration.UploadRecord, error)
	Observe(context.Context, string, coregeneration.UploadInput) (coregeneration.UploadRecord, error)
}
type Intake struct {
	Store     IntakeRepository
	Catalog   Catalog
	Originals Originals
	Uploads   Uploads
	Jobs      *apphost.BackgroundJobs
}

// Subject is supplied by the authenticated HTTP/controller boundary. It is not
// an input DTO. The original credential stays in process/private provider state.
type Subject struct {
	Owner, Token string
	Actor        apphost.BackgroundJobAuthorization
}

func (Subject) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private original generation actor>") }
func (Subject) MarshalJSON() ([]byte, error) { return nil, unavailable() }

var requestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func unavailable() error {
	return fault.New(503, "generation_intake_unavailable", "生成任务准备组件尚未连接")
}
func conflict() error {
	return fault.New(409, "generation_intake_conflict", "原请求已用于其他生成输入；不会重新领取执行权")
}

// Create prepares originals and atomically admits local business tasks. Its
// ports expose no Core Submit method: the owning background controller consumes
// only Admission.Permits from this exact successful call after local commit.
func (i *Intake) Create(ctx context.Context, subject Subject, id, project string, raw json.RawMessage, batch *generation.Batch) (generation.Admission, error) {
	var out generation.Admission
	if i == nil || i.Store == nil || i.Catalog == nil || i.Originals == nil || i.Uploads == nil || i.Jobs == nil {
		return out, unavailable()
	}
	if !requestID.MatchString(id) || !requestID.MatchString(project) || !subject.Actor.MatchesIdentity(subject.Owner, coregeneration.ApplicationID) {
		return out, conflict()
	}
	fresh := func(ctx context.Context) error { return subject.Actor.Refresh(ctx, i.Jobs, subject.Token) }
	if err := fresh(ctx); err != nil {
		return out, err
	}
	original, err := generationinput.Normalize(raw)
	if err != nil {
		return out, err
	}
	wanted, err := generation.InputFingerprint(subject.Owner, project, original, batch)
	if err != nil {
		return out, err
	}
	stored, err := i.Store.Get(ctx, subject.Owner, id)
	if err == nil {
		return i.replay(ctx, subject.Owner, id, wanted, stored, fresh)
	}
	var absent *fault.Error
	if !errors.As(err, &absent) || absent.Status != 404 {
		return out, err
	}
	var args struct {
		Kind  string `json:"kind"`
		Model string `json:"model_id"`
	}
	if json.Unmarshal(original.Arguments, &args) != nil {
		return out, conflict()
	}
	selection, err := i.Catalog.GenerationModel(ctx, subject.Token, protocol.GenerationModelRequest{ModelID: args.Model, Kind: args.Kind})
	if err != nil {
		return out, err
	}
	if err := fresh(ctx); err != nil {
		return out, err
	}
	rules := generationinput.ReferenceRules{FrameConstraints: selection.ReferenceRules.FrameConstraints, FrameReferenceSlots: selection.ReferenceRules.FrameReferenceSlots, SupportsSubject: selection.ReferenceRules.SupportsSubject}
	// Preserve the original field set. Normalizing an already default-filled
	// payload again would turn omitted provider fields into explicit inputs.
	snapshot, err := i.Store.PrepareGenerationSnapshot(ctx, subject.Owner, project, raw, rules)
	if err != nil {
		return out, err
	}
	count := 1
	if batch != nil {
		count = batch.GridSize
	}
	plan, err := generation.Build(project, selection, original, snapshot, count)
	if err != nil {
		return out, err
	}
	if err := batch.Validate(plan); err != nil {
		return out, err
	}
	ids, err := plan.References()
	if err != nil {
		return out, err
	}
	originals, err := i.Originals.Freeze(ctx, subject.Owner, project, plan.ID(), ids, fresh)
	if err != nil {
		return out, err
	}
	plan, err = plan.BindOriginals(originals)
	if err != nil {
		return out, err
	}
	stored, created, err := i.Store.Start(ctx, id, plan, subject.Actor, batch, fresh)
	if err != nil {
		return out, err
	}
	if !created {
		return i.replay(ctx, subject.Owner, id, wanted, stored, fresh)
	}
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			// This changes only a still-preparing decision. A lost confirmation
			// that already activated tasks can never be undone or resubmitted.
			_ = i.Store.AbortPreparing(cleanup, subject.Owner, plan.ID())
		}
	}()
	actorRaw, err := subject.Actor.PrivateJSON()
	if err != nil {
		return out, err
	}
	resources := map[string]protocol.Resource{}
	for _, o := range originals {
		input := coregeneration.UploadInput{Owner: subject.Owner, Project: project, Application: coregeneration.ApplicationID, AssetID: o.ID, Revision: o.Revision, SHA256: o.SHA256, Bytes: o.Bytes, Name: o.Name, MIME: o.MIME, BackgroundAuthorization: string(actorRaw), AttemptID: plan.ID()}
		record, permit, err := i.Uploads.Prepare(ctx, subject.Token, input)
		if err != nil {
			return out, err
		}
		if permit != nil {
			record, err = i.Uploads.UploadNew(ctx, subject.Token, permit)
		} else {
			record, err = i.Uploads.Observe(ctx, subject.Token, input)
		}
		if err != nil {
			return out, err
		}
		if record.Phase != "completed" || record.Resource == nil {
			return out, fault.New(503, "generation_upload_unconfirmed", "原件上传尚未确认；保留原回执，不重放旧准备")
		}
		resources[o.ID] = *record.Resource
	}
	commitFresh := func(ctx context.Context) error {
		if err := fresh(ctx); err != nil {
			return err
		}
		return i.Originals.CheckFrozen(ctx, plan, fresh)
	}
	out, err = i.Store.CommitPrepared(ctx, plan, resources, batch, commitFresh)
	committed = len(out.Records) > 0
	return out, err
}

func (i *Intake) replay(ctx context.Context, owner, id, wanted string, stored generation.StoredIntake, fresh func(context.Context) error) (generation.Admission, error) {
	var out generation.Admission
	original, err := stored.Plan.Original()
	if err != nil {
		return out, err
	}
	actual, err := generation.InputFingerprint(stored.Plan.Owner(), stored.Plan.Project(), original, stored.Batch)
	if err != nil || actual != wanted {
		return out, conflict()
	}
	if err := fresh(ctx); err != nil {
		return out, err
	}
	out, err = i.Store.Observe(ctx, owner, id)
	// A repository replay never grants execution ownership, even if an adapter
	// accidentally retained a prior in-process admission value.
	out.Permits = nil
	if authErr := fresh(ctx); authErr != nil {
		return generation.Admission{}, authErr
	}
	return out, err
}
