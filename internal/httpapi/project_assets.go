package httpapi

import (
	"context"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type ProjectAssetLinkRecords interface {
	CreateReference(context.Context, string, string, storage.AssetReferenceInput, func(context.Context) error) (assets.File, error)
	PatchReference(context.Context, string, string, string, storage.AssetReferencePatch, func(context.Context) error) (assets.File, error)
	DeleteReference(context.Context, string, string, string, int64, func(context.Context) error) (map[string]any, error)
	ImportAssets(context.Context, string, string, storage.AssetImportInput, func(context.Context) error) ([]assets.File, error)
}

type ProjectAssets struct{ Records ProjectAssetLinkRecords }

func (a ProjectAssets) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects/{project}"
	mux.HandleFunc("POST "+base+"/asset-references", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.AssetReferenceInput](w, r, 4<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.CreateReference(r.Context(), p.OwnerID, r.PathValue("project"), input, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("PATCH "+base+"/asset-references/{reference}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.AssetReferencePatch](w, r, 4<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.PatchReference(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("reference"), input, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("DELETE "+base+"/asset-references/{reference}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		expected, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil {
			return fault.New(422, "validation_error", "需要素材引用修订号")
		}
		out, err := a.Records.DeleteReference(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("reference"), expected, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("POST "+base+"/asset-imports", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.AssetImportInput](w, r, 64<<10)
		if err != nil {
			return err
		}
		items, err := a.Records.ImportAssets(r.Context(), p.OwnerID, r.PathValue("project"), input, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"items": items})
		return nil
	}))
}
