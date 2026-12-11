package httpapi

import (
	"context"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type CardGenerationRecords interface {
	Generate(context.Context, generationrun.Subject, string, string, storage.CardGenerationInput) (json.RawMessage, error)
}

type CardGenerations struct{ Records CardGenerationRecords }

func (a CardGenerations) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/asset-cards/{card}/generations", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.CardGenerationInput](w, r, 32<<10)
		if err != nil {
			return err
		}
		proof, err := actor.CaptureBackgroundJob(r.Context())
		if err != nil {
			return err
		}
		subject := generationrun.Subject{Owner: actor.OwnerID, Token: actor.Token, Actor: proof}
		out, err := a.Records.Generate(r.Context(), subject, r.PathValue("project"), r.PathValue("card"), input)
		if err != nil {
			return err
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
