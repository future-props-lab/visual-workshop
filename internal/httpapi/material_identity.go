package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type MaterialIdentity struct {
	Records interface {
		AssetCardLinks(context.Context, string, []string) (project.AssetCardLinks, error)
	}
}

func (api MaterialIdentity) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/asset-card-links", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		if !slices.Contains(actor.Actor.Scopes, "studio:private_read") {
			return fault.New(403, "forbidden", "当前授权不能读取素材关联")
		}
		raw, e := jsonio.Decode[json.RawMessage](w, r, 1<<20)
		if e != nil {
			return e
		}
		var in struct {
			IDs []string `json:"asset_ids"`
		}
		if json.Unmarshal(raw, &in) != nil {
			return fault.New(422, "validation_error", "需要素材编号数组")
		}
		if len(in.IDs) < 1 || len(in.IDs) > 500 {
			return fault.New(422, "validation_error", "需要1至500个素材编号")
		}
		if api.Records == nil {
			return fault.New(503, "material_identity_unavailable", "素材关联提供方尚未连接")
		}
		out, e := api.Records.AssetCardLinks(r.Context(), actor.OwnerID, in.IDs)
		if e != nil {
			return e
		}
		if e = actor.Refresh(r.Context()); e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
