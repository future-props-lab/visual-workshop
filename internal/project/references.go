package project

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// ReferencePolicy owns Canvas scope. Core provides only its transaction-bound
// placement/pin facts; it does not interpret Visual documents or node history.
type ReferencePolicy struct{}

func (ReferencePolicy) ResourceKinds() []string {
	return []string{"canvas", "generation", "generation-input", "card"}
}
func (p ReferencePolicy) Canonical(c assets.ReferenceChange) (assets.ReferenceChange, error) {
	if c.Kind == "card" {
		if c.MetadataAssets == nil || c.CarriedAssets == nil || len(*c.CarriedAssets) != 0 || !slices.Equal(c.Assets, *c.MetadataAssets) {
			return c, fault.New(422, "invalid_card_references", "新设定卡必须核对所有素材")
		}
		return assets.CanonicalScopedSelectedReference(c, p.ResourceKinds())
	}
	if c.Kind == "generation" || c.Kind == "generation-input" {
		// A new paid input requires fresh metadata for every original. Earlier
		// canvas/history pins are retention evidence, never a new read grant.
		if c.MetadataAssets == nil || c.CarriedAssets == nil || len(*c.CarriedAssets) != 0 {
			return c, fault.New(422, "invalid_generation_references", "生成输入必须完整核对当前原件，不继承历史读取权限")
		}
		canonical := assets.CanonicalSelectedReference
		if c.Kind == "generation-input" {
			canonical = assets.CanonicalScopedSelectedReference
		}
		out, err := canonical(c, p.ResourceKinds())
		if err != nil {
			return out, err
		}
		if !slices.Equal(out.Assets, *out.MetadataAssets) {
			return out, fault.New(422, "invalid_generation_references", "生成输入原件与元数据核对范围不一致")
		}
		return out, nil
	}
	if c.MetadataAssets == nil && c.CarriedAssets == nil {
		return assets.CanonicalBasicReference(c, p.ResourceKinds())
	}
	if c.MetadataAssets == nil || c.CarriedAssets == nil {
		return c, fault.New(422, "invalid_reference_kind", "画布素材描述与历史保留范围须同时声明")
	}
	if c.Kind == "canvas" && c.ScopeID != "" {
		return assets.CanonicalScopedSelectedReference(c, p.ResourceKinds())
	}
	return assets.CanonicalSelectedReference(c, p.ResourceKinds())
}
func (ReferencePolicy) Parse(raw json.RawMessage) (assets.ReferenceChange, error) {
	var kind struct {
		Kind    string `json:"resource_kind"`
		ScopeID string `json:"scope_id"`
	}
	if json.Unmarshal(raw, &kind) == nil && (kind.Kind == "card" || kind.Kind == "generation-input" || kind.Kind == "canvas" && kind.ScopeID != "") {
		return assets.ParseScopedSelectedReference(raw)
	}
	return assets.ParseSelectedReference(raw)
}
func (ReferencePolicy) ValidateAsset(c assets.ReferenceChange, a assets.Asset) error {
	if c.Kind == "card" {
		if a.GalgameProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid {
			return canvasAssetScope()
		}
		return nil // Assets checks owner; the writer rechecks every Visual media project.
	}
	projectID := c.ResourceID
	if c.Kind == "generation-input" {
		projectID = c.ScopeID
	}
	if projectID == "" || a.GalgameProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.ProjectID.Valid && a.ProjectID.String != projectID {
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
	if c.Kind == "card" {
		return nil
	}
	if a.ProjectID.Valid {
		return nil
	}
	projectID := c.ResourceID
	if c.Kind == "generation-input" {
		projectID = c.ScopeID
	}
	linked, err := facts.LinkedLibraryFile(ctx, projectID, a.ID)
	if err != nil {
		return err
	}
	if linked {
		return nil
	}
	if c.Kind == "canvas" && c.CarriedAssets != nil && slices.Contains(*c.CarriedAssets, a.ID) {
		inherited, err := facts.InheritedFile(ctx, a.ID)
		if err != nil {
			return err
		}
		if inherited {
			return nil
		}
		// ScopeID is the exact native plan proven by the provider's business
		// transaction. Its committed input pins may continue as retention only;
		// they cannot describe or reopen a newly unlinked input.
		if c.ScopeID != "" && c.MetadataAssets != nil && !slices.Contains(*c.MetadataAssets, a.ID) {
			if predecessor, ok := facts.(assets.CommittedReferenceFacts); ok {
				inherited, err := predecessor.InheritedFrom(ctx, "generation-input", c.ScopeID, a.ID)
				if err != nil {
					return err
				}
				if inherited {
					return nil
				}
			}
		}
	}
	return canvasAssetScope()
}
func (ReferencePolicy) CarryUnavailable(c assets.ReferenceChange, id string, cause error) bool {
	var problem *fault.Error
	return c.Kind == "canvas" && c.CarriedAssets != nil && slices.Contains(*c.CarriedAssets, id) && errors.As(cause, &problem) && (problem.Status == 404 || problem.Code == "canvas_asset_scope")
}
