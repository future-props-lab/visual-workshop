package httpapi

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"net/http"
)

type CardDeletionRepository interface {
	Impact(context.Context, string, project.CardSelection, func(context.Context) error) (project.CardDeletionImpact, error)
	Delete(context.Context, string, project.CardDeletionInput, func(context.Context) error) (project.CardCleanup, error)
}
type CardDeletions struct{ Records CardDeletionRepository }

func (a CardDeletions) Install(mux *http.ServeMux) {
	for _, operation := range []string{"deletion-impact", "deletions"} {
		mux.HandleFunc("POST /v1/visual-workshop/asset-cards/"+operation, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, e := creativePrincipal(r)
			if e != nil {
				return e
			}
			raw, e := jsonio.Decode[json.RawMessage](w, r, 16<<20)
			if e != nil {
				return e
			}
			var out any
			if operation == "deletion-impact" {
				in, err := project.DecodeCardSelection(raw)
				if err != nil {
					return err
				}
				out, e = a.Records.Impact(r.Context(), p.OwnerID, in, p.Refresh)
			} else {
				in, err := project.DecodeCardDeletion(raw)
				if err != nil {
					return err
				}
				out, e = a.Records.Delete(r.Context(), p.OwnerID, in, p.Refresh)
			}
			if e != nil {
				return e
			}
			if e = p.Refresh(r.Context()); e != nil {
				return e
			}
			jsonio.Write(w, 200, out)
			return nil
		}))
	}
}
