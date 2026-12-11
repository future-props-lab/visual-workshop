package storage

import (
	"context"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

// Freeze opens only current selected originals through the owning Assets port.
// It is deliberately separate from a SQL snapshot: hashing and authorization
// perform no IO while holding the provider's business transaction.
func (g *GenerationOriginals) Freeze(ctx context.Context, owner, project, planID string, ids []string, fresh func(context.Context) error) ([]generation.Original, error) {
	if g == nil || g.projects == nil || g.files == nil || fresh == nil || owner == "" || project == "" || planID == "" || len(ids) > coregeneration.MaxUploadReferences {
		return nil, fault.New(503, "generation_originals_unavailable", "当前原件读取组件尚未连接")
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	for i, id := range ids {
		if id == "" || i > 0 && id == ids[i-1] {
			return nil, generationOriginalChanged()
		}
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	if _, err := g.projects.Get(ctx, owner, project); err != nil {
		return nil, err
	}
	metadata, carried := slices.Clone(ids), []string{}
	change := assets.ReferenceChange{RequestID: planID, Kind: "generation", ResourceID: project, Expected: -1, Assets: ids, MetadataAssets: &metadata, CarriedAssets: &carried}
	out := make([]generation.Original, 0, len(ids))
	for _, id := range ids {
		if err := fresh(ctx); err != nil {
			return nil, err
		}
		before, err := g.files.DescribeSelectedOriginal(ctx, owner, "visual", change, id)
		if err != nil {
			return nil, err
		}
		if before.ID != id || before.ByteSize < 1 || before.ByteSize > coregeneration.MaxOriginalBytes {
			return nil, generationOriginalChanged()
		}
		file, opened, err := g.files.ContentSelectedOriginal(ctx, owner, "visual", change, id)
		if err != nil {
			if file != nil {
				file.Close()
			}
			return nil, err
		}
		if file == nil || opened != before {
			if file != nil {
				file.Close()
			}
			return nil, generationOriginalChanged()
		}
		digest, hashErr := coregeneration.FingerprintOriginal(ctx, file, before.ByteSize)
		closeErr := file.Close()
		if hashErr != nil {
			return nil, hashErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if err := fresh(ctx); err != nil {
			return nil, err
		}
		after, err := g.files.DescribeSelectedOriginal(ctx, owner, "visual", change, id)
		if err != nil {
			return nil, err
		}
		if before != after {
			return nil, generationOriginalChanged()
		}
		out = append(out, generation.Original{ID: id, Revision: before.Revision, Bytes: before.ByteSize, Name: before.OriginalFilename, MIME: before.MIMEType, SHA256: digest})
	}
	if _, err := g.projects.Get(ctx, owner, project); err != nil {
		return nil, err
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckFrozen is used before final admission and publication. It cannot accept
// a newer original under the same ID or replace the plan's confirmed receipts.
func (g *GenerationOriginals) CheckFrozen(ctx context.Context, plan generation.Plan, fresh func(context.Context) error) error {
	if !plan.OriginalsReady() {
		return generationOriginalChanged()
	}
	ids, err := plan.References()
	if err != nil {
		return err
	}
	want, err := plan.Originals()
	if err != nil {
		return err
	}
	got, err := g.Freeze(ctx, plan.Owner(), plan.Project(), plan.ID(), ids, fresh)
	if err != nil {
		return err
	}
	if !slices.Equal(got, want) {
		return generationOriginalChanged()
	}
	return nil
}
