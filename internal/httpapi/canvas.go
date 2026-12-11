package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type CanvasWriter interface {
	PutCanvas(context.Context, string, string, project.CanvasInput, func(context.Context) error) (project.Canvas, error)
}
type Canvas struct{ Writer CanvasWriter }

func (api Canvas) Install(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/visual-workshop/projects/{project}/canvas", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		raw, err := jsonio.Decode[json.RawMessage](w, r, 8<<20)
		if err != nil {
			return err
		}
		input, err := project.DecodeCanvas(raw)
		if err != nil {
			return err
		}
		result, err := api.Writer.PutCanvas(r.Context(), actor.OwnerID, r.PathValue("project"), input, actor.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, result)
		return nil
	}))
}
