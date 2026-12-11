package httpapi

import (
	"context"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"net/http"
)

type ScriptUpdateRecords interface {
	UpdateScript(context.Context, string, string, project.ScriptUpdateInput) (json.RawMessage, error)
}

type ScriptWrites struct{ Records ScriptUpdateRecords }

func (a ScriptWrites) Install(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/visual-workshop/projects/{project}/script", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[project.ScriptUpdateInput](w, r, 2<<20)
		if err != nil {
			return err
		}
		out, err := a.Records.UpdateScript(r.Context(), p.OwnerID, r.PathValue("project"), input)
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
