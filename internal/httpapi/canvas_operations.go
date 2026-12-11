package httpapi

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type CanvasOperationRecords interface {
	ApplyCanvasOperations(context.Context, string, string, storage.CanvasOperationInput, func(context.Context) error) (project.Canvas, error)
}

type CanvasOperations struct{ Records CanvasOperationRecords }

func (a CanvasOperations) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/canvas/operations", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.CanvasOperationInput](w, r, 4<<20)
		if err != nil {
			return err
		}
		out, err := a.Records.ApplyCanvasOperations(r.Context(), p.OwnerID, r.PathValue("project"), input, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
