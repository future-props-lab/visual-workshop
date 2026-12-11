package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/migration"
)

// Kept separate from the approved frozen-database request: account selectors
// and output paths are private machine inputs and never printed in reports.
type selectionRequest struct {
	BusinessRequest string `json:"business_request"`
	OwnerID         string `json:"owner_id"`
	OutputFile      string `json:"output_file"`
}

func exportSelection(ctx context.Context, path string) (migration.SourceBusinessSelectionReceipt, error) {
	raw, err := privatefile.Read(path, 16<<10)
	if err != nil {
		return migration.SourceBusinessSelectionReceipt{}, migration.ErrSourceBusiness
	}
	var q selectionRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil {
		return migration.SourceBusinessSelectionReceipt{}, migration.ErrSourceBusiness
	}
	var rest any
	if d.Decode(&rest) != io.EOF {
		return migration.SourceBusinessSelectionReceipt{}, migration.ErrSourceBusiness
	}
	r, err := approved(q.BusinessRequest)
	if err != nil {
		return migration.SourceBusinessSelectionReceipt{}, err
	}
	return migration.ExportSourceBusinessSelection(ctx, r, q.OwnerID, q.OutputFile)
}
