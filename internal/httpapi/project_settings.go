package httpapi

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type SettingRecords interface {
	Create(context.Context, string, string, storage.SettingCreateInput) (map[string]any, error)
	Update(context.Context, string, string, string, storage.SettingUpdateInput) (map[string]any, error)
	Associate(context.Context, string, string, string, storage.SettingAssociationInput) (map[string]any, error)
	Impact(context.Context, string, string, string, string) (map[string]any, error)
	CardImpact(context.Context, string, string) (map[string]any, error)
}

type ProjectSettings struct{ Records SettingRecords }

func (a ProjectSettings) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects/{project}/settings"
	mux.HandleFunc("POST "+base, endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.SettingCreateInput](w, r, 64<<10)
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
	mux.HandleFunc("PUT "+base+"/{setting}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.SettingUpdateInput](w, r, 64<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.Update(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("setting"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{setting}/impact", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := a.Records.Impact(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("setting"), r.URL.Query().Get("card_id"))
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("POST "+base+"/{setting}/association", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.SettingAssociationInput](w, r, 64<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.Associate(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("setting"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET /v1/visual-workshop/asset-cards/{card}/settings/impact", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := a.Records.CardImpact(r.Context(), p.OwnerID, r.PathValue("card"))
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
