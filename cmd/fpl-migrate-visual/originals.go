package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"

	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/migration"
)

type originalsRequest struct {
	BusinessRequest string                        `json:"business_request"`
	ApplicationRoot string                        `json:"application_root"`
	OwnerID         string                        `json:"owner_id"`
	Core            coreoriginals.Config          `json:"core"`
	Metadata        coreoriginals.MetadataRequest `json:"metadata"`
}

func withOriginalMaintenance(ctx context.Context, path string, operation func(migration.SourceBusinessRequest, string, *coreoriginals.Store, coreoriginals.Inventory) error) (resultErr error) {
	if operation == nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return migration.ErrSourceBusiness
	}
	if _, err := privatefile.CheckRoot(filepath.Dir(path)); err != nil {
		return migration.ErrSourceBusiness
	}
	raw, err := privatefile.Read(path, 32<<10)
	if err != nil {
		return migration.ErrSourceBusiness
	}
	var q originalsRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil {
		return migration.ErrSourceBusiness
	}
	var rest any
	if d.Decode(&rest) != io.EOF {
		return migration.ErrSourceBusiness
	}
	r, err := approved(q.BusinessRequest)
	if err != nil {
		return err
	}
	if q.Core.Source.ManifestSHA256 != r.BundleID || q.Core.Source.Revision != r.SourceRevision {
		return migration.ErrSourceBusiness
	}
	core, err := coreoriginals.Open(ctx, q.Core)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, core.Close()) }()
	return core.WithInventory(ctx, q.Metadata, q.OwnerID, func(inventory coreoriginals.Inventory) error { return operation(r, q.ApplicationRoot, core, inventory) })
}
func assembleOriginals(ctx context.Context, path string) (result migration.OriginalAssemblyResult, resultErr error) {
	err := withOriginalMaintenance(ctx, path, func(r migration.SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) error {
		var err error
		result, err = migration.AssembleSourceOriginals(ctx, r, root, core, inventory)
		return err
	})
	return result, err
}
func assembleOrganization(ctx context.Context, path string) (result migration.OrganizationAssemblyResult, resultErr error) {
	err := withOriginalMaintenance(ctx, path, func(r migration.SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) error {
		var err error
		result, err = migration.AssembleSourceOrganization(ctx, r, root, core, inventory)
		return err
	})
	return result, err
}
func verifyPublication(ctx context.Context, path string) (result migration.VisualPublicationResult, resultErr error) {
	err := withOriginalMaintenance(ctx, path, func(r migration.SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) error {
		var err error
		result, err = migration.VerifySourceVisualPublication(ctx, r, root, core, inventory)
		return err
	})
	return result, err
}
