package httpapi

import (
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"net/http"
	"strconv"
	"strings"
)

type CreativeReadModel interface {
	Script(context.Context, string, string) (json.RawMessage, error)
	Storyboard(context.Context, string, string) (json.RawMessage, error)
	Settings(context.Context, string, string) ([]json.RawMessage, error)
	Cards(context.Context, string, string) ([]json.RawMessage, error)
	Generations(context.Context, string, project.GenerationQuery, bool) (json.RawMessage, error)
	Generation(context.Context, string, string, bool) (json.RawMessage, error)
}
type Reads struct{ Records CreativeReadModel }

func queryInt(r *http.Request, name string, otherwise int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return otherwise, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fault.New(422, "validation_error", "查询参数无效")
	}
	return value, nil
}
func queryBool(r *http.Request, name string) (bool, error) {
	switch strings.ToLower(r.URL.Query().Get(name)) {
	case "", "false", "0", "off", "no":
		return false, nil
	case "true", "1", "on", "yes":
		return true, nil
	default:
		return false, fault.New(422, "validation_error", "查询参数无效")
	}
}
func (a Reads) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop"
	for _, batches := range []bool{false, true} {
		path := "/generation-tasks"
		if batches {
			path = "/generation-batches"
		}
		mux.HandleFunc("GET "+base+path+"/{task}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, err := apphost.Current(r.Context())
			if err != nil {
				return err
			}
			out, err := a.Records.Generation(r.Context(), p.OwnerID, r.PathValue("task"), batches)
			if err != nil {
				return err
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			jsonio.Write(w, 200, out)
			return nil
		}))
		mux.HandleFunc("GET "+base+path, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, err := apphost.Current(r.Context())
			if err != nil {
				return err
			}
			page, err := queryInt(r, "page", 1)
			if err != nil {
				return err
			}
			size, err := queryInt(r, "page_size", 50)
			if err != nil {
				return err
			}
			current, err := queryBool(r, "current_nodes")
			if err != nil {
				return err
			}
			if page < 1 || size < 1 || size > 100 || page > (int(^uint(0)>>1)/size) {
				return fault.New(422, "validation_error", "分页范围无效")
			}
			q := r.URL.Query()
			out, err := a.Records.Generations(r.Context(), p.OwnerID, project.GenerationQuery{Project: q.Get("project_id"), Node: q.Get("canvas_node_id"), Kind: q.Get("kind"), Status: q.Get("status"), Page: page, PageSize: size, CurrentNodes: current}, batches)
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
	for _, kind := range []string{"script", "settings", "storyboard", "asset-cards"} {
		mux.HandleFunc("GET "+base+"/projects/{project}/"+kind, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, err := apphost.Current(r.Context())
			if err != nil {
				return err
			}
			var out any
			switch kind {
			case "script":
				out, err = a.Records.Script(r.Context(), p.OwnerID, r.PathValue("project"))
			case "settings":
				out, err = a.Records.Settings(r.Context(), p.OwnerID, r.PathValue("project"))
			case "storyboard":
				out, err = a.Records.Storyboard(r.Context(), p.OwnerID, r.PathValue("project"))
			case "asset-cards":
				out, err = a.Records.Cards(r.Context(), p.OwnerID, r.PathValue("project"))
			}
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
	mux.HandleFunc("GET "+base+"/asset-cards", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := a.Records.Cards(r.Context(), p.OwnerID, "")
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
