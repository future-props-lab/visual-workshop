package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type ProjectDeletionRepository interface {
	Impact(context.Context, string, string) (project.DeletionImpact, error)
	Delete(context.Context, string, string, int64, project.DeletionInput, func(context.Context) error) error
}
type ProjectDeletion struct{ Repository ProjectDeletionRepository }

func (api ProjectDeletion) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/visual-workshop/projects/{project}/deletion-impact", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		out, e := api.Repository.Impact(r.Context(), p.OwnerID, r.PathValue("project"))
		if e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("DELETE /v1/visual-workshop/projects/{project}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		expected, e := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if e != nil || expected < 0 {
			return fault.New(422, "validation_error", "需要项目修订版本")
		}
		in, e := jsonio.Decode[project.DeletionInput](w, r, 128<<10)
		if e != nil {
			return e
		}
		if e = api.Repository.Delete(r.Context(), p.OwnerID, r.PathValue("project"), expected, in, p.Refresh); e != nil {
			return e
		}
		jsonio.Write(w, 200, map[string]bool{"deleted": true})
		return nil
	}))
}
