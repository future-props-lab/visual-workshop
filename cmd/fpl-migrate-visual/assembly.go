package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourcebusiness"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/migration"
)

type assemblyRequest struct {
	BusinessRequest string `json:"business_request"`
	ApplicationRoot string `json:"application_root"`
}

func assembleBusiness(ctx context.Context, path string) (migration.BusinessAssemblyReceipt, error) {
	var empty migration.BusinessAssemblyReceipt
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return empty, migration.ErrSourceBusiness
	}
	if _, err := privatefile.CheckRoot(filepath.Dir(path)); err != nil {
		return empty, migration.ErrSourceBusiness
	}
	raw, err := privatefile.Read(path, 16<<10)
	if err != nil {
		return empty, migration.ErrSourceBusiness
	}
	var q assemblyRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil {
		return empty, migration.ErrSourceBusiness
	}
	var rest any
	if d.Decode(&rest) != io.EOF {
		return empty, migration.ErrSourceBusiness
	}
	r, err := approved(q.BusinessRequest)
	if err != nil {
		return empty, err
	}
	return migration.AssembleSourceBusiness(ctx, r, q.ApplicationRoot)
}

func preserveSidefiles(ctx context.Context, path string) (sourcebusiness.TreeArchiveReceipt, error) {
	var empty sourcebusiness.TreeArchiveReceipt
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return empty, migration.ErrSourceBusiness
	}
	if _, err := privatefile.CheckRoot(filepath.Dir(path)); err != nil {
		return empty, migration.ErrSourceBusiness
	}
	raw, err := privatefile.Read(path, 16<<10)
	if err != nil {
		return empty, migration.ErrSourceBusiness
	}
	var q assemblyRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil {
		return empty, migration.ErrSourceBusiness
	}
	var rest any
	if d.Decode(&rest) != io.EOF {
		return empty, migration.ErrSourceBusiness
	}
	r, err := approved(q.BusinessRequest)
	if err != nil {
		return empty, err
	}
	return migration.PreserveSourceSidefiles(ctx, r, q.ApplicationRoot)
}
