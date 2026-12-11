package httpapi

import (
	"context"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type CardRegroupRecords interface {
	RegroupCards(context.Context, string, storage.CardRegroupInput) ([]json.RawMessage, error)
}

type CardRegroup struct{ Records CardRegroupRecords }

func (a CardRegroup) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/asset-cards/regroup", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.CardRegroupInput](w, r, 64<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.RegroupCards(r.Context(), p.OwnerID, input)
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
