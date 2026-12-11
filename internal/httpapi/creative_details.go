package httpapi

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"net/http"
)

type CreativeDetailRecords interface {
	Card(context.Context, string, string, string) (json.RawMessage, error)
	CreationLinks(context.Context, string, string) (json.RawMessage, error)
	PrevisScenes(context.Context, string, string) ([]json.RawMessage, error)
	PrevisScene(context.Context, string, string, string) (json.RawMessage, error)
	NodeOutputs(context.Context, string, string, string, int, int) (json.RawMessage, error)
	NodeOutput(context.Context, string, string, string, string) (json.RawMessage, error)
}
type CreativeDetails struct{ Records CreativeDetailRecords }

func (a CreativeDetails) Install(mux *http.ServeMux) {
	for _, path := range []string{"/v1/visual-workshop/asset-cards/{card}", "/v1/visual-workshop/projects/{project}/asset-cards/{card}", "/v1/visual-workshop/projects/{project}/creation-links", "/v1/visual-workshop/projects/{project}/previs-scenes", "/v1/visual-workshop/projects/{project}/previs-scenes/{scene}", "/v1/visual-workshop/projects/{project}/nodes/{node}/outputs", "/v1/visual-workshop/projects/{project}/nodes/{node}/outputs/{output}"} {
		mux.HandleFunc("GET "+path, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, e := apphost.Current(r.Context())
			if e != nil {
				return e
			}
			var out any
			switch {
			case r.PathValue("card") != "":
				out, e = a.Records.Card(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("card"))
			case r.PathValue("output") != "":
				out, e = a.Records.NodeOutput(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), r.PathValue("output"))
			case r.PathValue("node") != "":
				page, err := queryInt(r, "page", 1)
				if err != nil {
					return err
				}
				size, err := queryInt(r, "page_size", 50)
				if err != nil {
					return err
				}
				out, e = a.Records.NodeOutputs(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), page, size)
			case r.PathValue("scene") != "":
				out, e = a.Records.PrevisScene(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("scene"))
			case path == "/v1/visual-workshop/projects/{project}/previs-scenes":
				out, e = a.Records.PrevisScenes(r.Context(), p.OwnerID, r.PathValue("project"))
			default:
				out, e = a.Records.CreationLinks(r.Context(), p.OwnerID, r.PathValue("project"))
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
