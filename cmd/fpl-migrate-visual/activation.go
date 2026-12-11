package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/migration"
	"io"
	"path/filepath"
)

func activatePublication(ctx context.Context, path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return migration.ErrSourceBusiness
	}
	if _, err := privatefile.CheckRoot(filepath.Dir(path)); err != nil {
		return err
	}
	raw, err := privatefile.Read(path, 16<<10)
	if err != nil {
		return err
	}
	var q struct {
		Root        string `json:"application_root"`
		Publication string `json:"publication_sha256"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || q.Root == "" || q.Publication == "" {
		return migration.ErrSourceBusiness
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return migration.ErrSourceBusiness
	}
	return migration.ActivateSourceVisualPublication(ctx, q.Root, q.Publication)
}
