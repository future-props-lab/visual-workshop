package httpapi

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type ReferenceImageRecords interface {
	Register(context.Context, string, string, storage.ReferenceImageInput, func(context.Context) error) (map[string]any, error)
}

type ReferenceImages struct{ Records ReferenceImageRecords }

func (a ReferenceImages) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/reference-images", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.ReferenceImageInput](w, r, 16<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.Register(r.Context(), p.OwnerID, r.PathValue("project"), input, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
