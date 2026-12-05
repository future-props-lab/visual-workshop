package project

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/future-props-lab/fpl-core/apphost/assets"
	"github.com/future-props-lab/fpl-kit/fault"
)

// ReferencePolicy owns Canvas scope. Core provides only its transaction-bound
// placement/pin facts; it does not interpret Visual documents or node history.
type ReferencePolicy struct{}

func (ReferencePolicy) ResourceKinds() []string { return []string{"canvas"} }
func (p ReferencePolicy) Canonical(c assets.ReferenceChange) (assets.ReferenceChange, error) {
	if c.MetadataAssets == nil && c.CarriedAssets == nil {
		return assets.CanonicalBasicReference(c, p.ResourceKinds())
	}
	if c.MetadataAssets == nil || c.CarriedAssets == nil {
		return c, fault.New(422, "invalid_reference_kind", "画布素材描述与历史保留范围须同时声明")
	}
	return assets.CanonicalSelectedReference(c, p.ResourceKinds())
}
func (ReferencePolicy) Parse(raw json.RawMessage) (assets.ReferenceChange, error) {
	return assets.ParseSelectedReference(raw)
}
func (ReferencePolicy) ValidateAsset(c assets.ReferenceChange, a assets.Asset) error {
	if a.GalgameProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.ProjectID.Valid && a.ProjectID.String != c.ResourceID {
		return canvasAssetScope()
	}
	return nil
}
func canvasAssetScope() error {
	return fault.New(422, "canvas_asset_scope", "素材不属于当前画布项目")
}
func (p ReferencePolicy) ValidateSelectedAsset(ctx context.Context, facts assets.ReferenceFacts, c assets.ReferenceChange, a assets.Asset) error {
	if err := p.ValidateAsset(c, a); err != nil {
		return err
	}
	if a.ProjectID.Valid {
		return nil
	}
	linked, err := facts.LinkedLibraryFile(ctx, c.ResourceID, a.ID)
	if err != nil {
		return err
	}
	if linked {
		return nil
	}
	if c.CarriedAssets != nil && slices.Contains(*c.CarriedAssets, a.ID) {
		inherited, err := facts.InheritedFile(ctx, a.ID)
		if err != nil {
			return err
		}
		if inherited {
			return nil
		}
	}
	return canvasAssetScope()
}
func (ReferencePolicy) CarryUnavailable(c assets.ReferenceChange, id string, cause error) bool {
	var problem *fault.Error
	return c.CarriedAssets != nil && slices.Contains(*c.CarriedAssets, id) && errors.As(cause, &problem) && (problem.Status == 404 || problem.Code == "canvas_asset_scope")
}
