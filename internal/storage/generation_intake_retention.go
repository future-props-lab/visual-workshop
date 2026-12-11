package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

// GenerationRetention binds one locally prepared, current-scope pinset to this
// repository and exact immutable plan. It cannot be decoded from HTTP or disk.
// It contains no permission to access an original or issue paid work.
type GenerationRetention struct {
	store    *GenerationIntakes
	digest   string
	prepared retention.Prepared
}

func (*GenerationRetention) MarshalJSON() ([]byte, error) { return nil, intakeConflict() }
func (*GenerationRetention) Format(s fmt.State, _ rune) {
	fmt.Fprint(s, "<private generation input retention>")
}
func (s *GenerationIntakes) PrepareRetention(ctx context.Context, plan generation.Plan, fresh func(context.Context) error) (*GenerationRetention, error) {
	if s.projects.References == nil || fresh == nil || !plan.OriginalsReady() {
		return nil, intakeConflict()
	}
	gate := s.gate(plan.ID())
	if gate == nil {
		return nil, intakeConflict()
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if !gate.live {
		return nil, intakeConflict()
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	stored, _, err := readIntakeByID(ctx, s.projects.db, plan.Owner(), plan.ID())
	if err != nil {
		return nil, err
	}
	if stored.State != "preparing" || stored.Plan.Digest() != plan.Digest() {
		return nil, intakeConflict()
	}
	refs, err := plan.References()
	if err != nil {
		return nil, err
	}
	metadata, carried := slices.Clone(refs), []string{}
	change := assets.ReferenceChange{RequestID: "generation-input-" + plan.ID(), Kind: "generation-input", ResourceID: plan.ID(), ScopeID: plan.Project(), Expected: -1, Assets: refs, MetadataAssets: &metadata, CarriedAssets: &carried}
	prepared, err := s.projects.References.PrepareAttempt(ctx, plan.Owner(), change)
	if err != nil {
		return nil, err
	}
	cap := &GenerationRetention{store: s, digest: plan.Digest(), prepared: prepared}
	if err := cap.matches(s, plan); err != nil {
		return nil, errors.Join(err, s.projects.References.AbortAfterRollback(ctx, prepared))
	}
	if err := fresh(ctx); err != nil {
		return nil, errors.Join(err, s.projects.References.AbortAfterRollback(ctx, prepared))
	}
	return cap, nil
}
func (p *GenerationRetention) matches(s *GenerationIntakes, plan generation.Plan) error {
	if p == nil || p.store != s || p.digest != plan.Digest() || p.prepared.Owner != plan.Owner() || p.prepared.IntentID == "" {
		return intakeConflict()
	}
	refs, err := plan.References()
	if err != nil {
		return err
	}
	c := p.prepared.Change
	if c.Kind != "generation-input" || c.ResourceID != plan.ID() || c.ScopeID != plan.Project() || c.Expected != -1 || !slices.Equal(c.Assets, refs) || c.MetadataAssets == nil || !slices.Equal(*c.MetadataAssets, refs) || c.CarriedAssets == nil || len(*c.CarriedAssets) != 0 || p.prepared.Metadata == nil {
		return intakeConflict()
	}
	originals, err := plan.Originals()
	if err != nil || !plan.OriginalsReady() {
		return intakeConflict()
	}
	byID := map[string]generation.Original{}
	for _, o := range originals {
		byID[o.ID] = o
	}
	described := make([]string, 0, len(*p.prepared.Metadata))
	for _, a := range *p.prepared.Metadata {
		o, ok := byID[a.ID]
		if !ok || a.Revision != o.Revision || a.ByteSize != o.Bytes || a.OriginalFilename != o.Name || a.MIMEType != o.MIME {
			return intakeConflict()
		}
		described = append(described, a.ID)
	}
	slices.Sort(described)
	if !slices.Equal(described, refs) {
		return intakeConflict()
	}
	return nil
}

// AbortRetention is limited to a known unactivated decision. A concurrent or
// unknown business COMMIT keeps its outbox and cannot be rolled back here.
func (s *GenerationIntakes) AbortRetention(ctx context.Context, cap *GenerationRetention) error {
	if cap == nil || cap.store != s {
		return intakeConflict()
	}
	stored, _, err := readIntakeByID(ctx, s.projects.db, cap.prepared.Owner, cap.prepared.Change.ResourceID)
	if err != nil {
		return err
	}
	if stored.State == "active" {
		return intakeConflict()
	}
	if stored.Plan.Digest() != cap.digest {
		return intakeConflict()
	}
	tasks, err := stored.Plan.Tasks()
	if err != nil {
		return err
	}
	for _, task := range tasks {
		var n int
		if err := s.projects.db.QueryRowContext(ctx, `SELECT count(*) FROM dispatch WHERE id=?`, task.ID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return intakeConflict()
		}
	}
	return s.projects.References.AbortAfterRollback(ctx, cap.prepared)
}

var _ json.Marshaler = (*GenerationRetention)(nil)
