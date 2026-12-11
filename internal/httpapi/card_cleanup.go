package httpapi

import (
	"context"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type CardCleanupRecords interface {
	Pending(context.Context, string) ([]project.CardCleanupSummary, error)
	Status(context.Context, string, string) (project.CardCleanup, error)
	Retry(context.Context, string, string, func(context.Context) error) (project.CardCleanup, error)
}
type CardCleanups struct{ Records CardCleanupRecords }

func (a CardCleanups) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/visual-workshop/asset-cards/cleanups", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		out, e := a.Records.Pending(r.Context(), p.OwnerID)
		if e != nil {
			return e
		}
		if e = p.Refresh(r.Context()); e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	for _, method := range []string{"GET", "POST"} {
		path := "/v1/visual-workshop/asset-cards/cleanups/{request}"
		if method == "POST" {
			path += "/retry"
		}
		mux.HandleFunc(method+" "+path, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, e := apphost.Current(r.Context())
			if r.Method == "POST" {
				p, e = creativePrincipal(r)
			}
			if e != nil {
				return e
			}
			id := r.PathValue("request")
			if _, e = uuid.Parse(id); e != nil {
				return fault.New(422, "validation_error", "需要有效的原清理请求标识")
			}
			var out project.CardCleanup
			if r.Method == "POST" {
				out, e = a.Records.Retry(r.Context(), p.OwnerID, id, p.Refresh)
			} else {
				out, e = a.Records.Status(r.Context(), p.OwnerID, id)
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
