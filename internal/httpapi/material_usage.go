package httpapi

import (
	"context"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"net/http"
)

type MaterialUsageSource interface {
	Read(context.Context, string) (json.RawMessage, error)
}

type MaterialUsage struct{ Records MaterialUsageSource }

func (a MaterialUsage) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/visual-workshop/material-usage", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		out, err := a.Records.Read(r.Context(), p.OwnerID)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
