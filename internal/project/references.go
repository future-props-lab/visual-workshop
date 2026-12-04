package project

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/apphost/assets"
	"github.com/future-props-lab/fpl-kit/fault"
)

// ReferencePolicy is Visual-owned. Extended canvas/history/task policies are
// added here; the common pin transaction does not invent their scope.
type ReferencePolicy struct{}

func (ReferencePolicy) ResourceKinds() []string { return []string{"canvas"} }

func (ReferencePolicy) Canonical(c assets.ReferenceChange) (assets.ReferenceChange, error) {
	return assets.CanonicalBasicReference(c, []string{"canvas"})
}
func (ReferencePolicy) Parse(raw json.RawMessage) (assets.ReferenceChange, error) {
	return assets.ParseBasicReference(raw)
}
func (ReferencePolicy) ValidateAsset(c assets.ReferenceChange, a assets.Asset) error {
	if a.GalgameProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.ProjectID.Valid && a.ProjectID.String != c.ResourceID {
		return fault.New(422, "canvas_asset_scope", "素材不属于当前画布项目")
	}
	return nil
}
