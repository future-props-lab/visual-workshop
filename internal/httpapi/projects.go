package httpapi

import (
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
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
	projects := projecthttp.Collection[project.Project, project.CreateInput, project.PatchInput]{
		Repository: p.Service.Repository,
		Service:    p.Service,
	}
	mux.HandleFunc("GET "+base, endpoint(projects.List))
	mux.HandleFunc("POST "+base, endpoint(projects.Create))
	mux.HandleFunc("GET "+base+"/{project}", endpoint(projects.Get))
	mux.HandleFunc("PATCH "+base+"/{project}", endpoint(projects.Patch))
	mux.HandleFunc("GET "+base+"/{project}/canvas", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := p.Service.Repository.Canvas(r.Context(), actor.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, actor, out, err)
	}))
}
