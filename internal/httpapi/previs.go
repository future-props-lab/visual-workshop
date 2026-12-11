package httpapi

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type PrevisSceneRecords interface {
	Create(context.Context, string, string, storage.PrevisSceneInput) (json.RawMessage, error)
	Update(context.Context, string, string, string, storage.PrevisSceneInput) (json.RawMessage, error)
	Delete(context.Context, string, string, string, int64) (map[string]any, error)
}

type PrevisScenes struct{ Records PrevisSceneRecords }

func (a PrevisScenes) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects/{project}/previs-scenes"
	mux.HandleFunc("POST "+base, endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.PrevisSceneInput](w, r, 4<<20)
		if err != nil {
			return err
		}
		out, err := a.Records.Create(r.Context(), p.OwnerID, r.PathValue("project"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 201, out)
		return nil
	}))
	mux.HandleFunc("PUT "+base+"/{scene}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.PrevisSceneInput](w, r, 4<<20)
		if err != nil {
			return err
		}
		out, err := a.Records.Update(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("scene"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("DELETE "+base+"/{scene}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		expected, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil {
			return fault.New(422, "validation_error", "需要预演场景修订号")
		}
		out, err := a.Records.Delete(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("scene"), expected)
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
