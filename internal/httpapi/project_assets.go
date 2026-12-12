package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"github.com/google/uuid"
)

type ProjectAssetLinkRecords interface {
	ImportToLibrary(context.Context, string, string, storage.LibraryImportInput, func(context.Context) error) ([]assets.File, error)
	CreateReference(context.Context, string, string, storage.AssetReferenceInput, func(context.Context) error) (assets.File, error)
	PatchReference(context.Context, string, string, string, storage.AssetReferencePatch, func(context.Context) error) (assets.File, error)
	DeleteReference(context.Context, string, string, string, int64, func(context.Context) error) (map[string]any, error)
	ImportAssets(context.Context, string, string, string, storage.AssetImportInput, func(context.Context) error) ([]assets.File, error)
}

type ProjectAssets struct{ Records ProjectAssetLinkRecords }

func (a ProjectAssets) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects/{project}"
	mux.HandleFunc("POST /v1/file-library/asset-imports", endpoint(a.importAssets))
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
	mux.HandleFunc("POST "+base+"/asset-imports", endpoint(a.importAssets))
}

func (a ProjectAssets) importAssets(w http.ResponseWriter, r *http.Request) error {
	p, err := creativePrincipal(r)
	if err != nil {
		return err
	}
	request := r.Header.Get("X-FPL-Operation-ID")
	if request == "" {
		request = uuid.NewString()
	}
	var items []assets.File
	refresh := p.Refresh
	if project := r.PathValue("project"); project != "" {
		input, e := jsonio.Decode[storage.AssetImportInput](w, r, 64<<10)
		if e != nil {
			return e
		}
		items, err = a.Records.ImportAssets(r.Context(), p.OwnerID, project, request, input, refresh)
	} else {
		input, e := jsonio.Decode[storage.LibraryImportInput](w, r, 64<<10)
		if e != nil {
			return e
		}
		refresh = p.RefreshBrowserWrite
		items, err = a.Records.ImportToLibrary(r.Context(), p.OwnerID, request, input, refresh)
	}
	if err != nil {
		return err
	}
	if err = refresh(r.Context()); err != nil {
		return err
	}
	w.Header().Set("X-FPL-Operation-ID", request)
	jsonio.Write(w, http.StatusOK, map[string]any{"items": items})
	return nil
}
