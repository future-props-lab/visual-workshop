package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
	"net/http"
)

type Projects struct{ Service project.Service }

func endpoint(next func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := next(w, r); err != nil {
			fault.WriteProblem(w, r, err)
		}
	}
}
func (p Projects) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects"
	mux.HandleFunc("GET "+base, endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		items, err := p.Service.Repository.List(r.Context(), actor.OwnerID)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"items": items})
		return nil
	}))
	mux.HandleFunc("POST "+base, endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[project.CreateInput](w, r, 4096)
		if err != nil {
			return err
		}
		request, err := operations.ProjectRequestID(r.Header)
		if err != nil {
			return err
		}
		if request == "" {
			request = uuid.NewString()
		}
		out, err := p.Service.Create(r.Context(), actor.OwnerID, request, input, actor.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := p.Service.Repository.Get(r.Context(), actor.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("PATCH "+base+"/{project}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[project.PatchInput](w, r, 4096)
		if err != nil {
			return err
		}
		out, err := p.Service.Patch(r.Context(), actor.OwnerID, r.PathValue("project"), input, actor.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}/canvas", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := p.Service.Repository.Canvas(r.Context(), actor.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
